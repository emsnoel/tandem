package controller

// Reading the reviewer's reply to the feature review: finding it in the pane or
// log, recording it, telling the reviewer why a reply was refused, and the
// deadline for an unanswered prompt.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/emsnoel/tandem/internal/agent"
	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// featureReviewWindow is how long a delivered feature prompt may wait for a
// valid reply, counted from when the reviewer is first seen finished, before
// the run pauses.
var featureReviewWindow = 10 * time.Minute

// readFeatureReview records the reply to the run's open feature review once its
// prompt has settled. A reply that is refused is told to the reviewer once. A
// prompt that stays unanswered past featureReviewWindow pauses the run, as a
// task review's deadline does.
func (c *Controller) readFeatureReview(ctx context.Context, pr runner.PaneReader, run state.Run, cfg runConfig) error {
	if !featureReplyAllowed(run) {
		return nil
	}
	fr, found, err := c.d.State.LatestFeatureReview(ctx, run.ID)
	if err != nil || !found || fr.State != state.FeatureReviewOpen {
		return err
	}
	prompt, err := c.featurePromptOf(ctx, run.ID, fr)
	if err != nil || prompt == nil {
		return err
	}
	done, err := c.takeFeatureReply(ctx, pr, run, cfg, &fr, *prompt)
	if err != nil || done {
		return err
	}
	if run.State != "running" || fr.AskedMS == 0 || c.d.Now().UnixMilli()-fr.AskedMS <= featureReviewWindow.Milliseconds() {
		return nil
	}
	return c.d.State.SetRunPausedFor(ctx, run.ID, pauseReview, "", prompt.ID)
}

// takeFeatureReply reads the reply to the review once its pane has settled and
// records it. It says whether the review needs nothing more this pass: it was
// recorded, or the run paused because the tree changed.
func (c *Controller) takeFeatureReply(ctx context.Context, pr runner.PaneReader, run state.Run, cfg runConfig, fr *state.FeatureReview, prompt workflow.Effect) (bool, error) {
	obs, err := c.settledPrompt(ctx, cfg, prompt.ID)
	if errors.Is(err, errReviewerNotSettled) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// The window starts when the reviewer is first seen finished, so a reviewer
	// still working is not timed.
	if fr.AskedMS == 0 {
		if err := c.d.State.MarkFeatureReviewAsked(ctx, fr.ID); err != nil {
			return false, err
		}
		fr.AskedMS = c.d.Now().UnixMilli()
	}
	kind, name := cfg.agentFor(prompt)
	pane, paneScreen := cachedPaneReader(ctx, pr, name)
	texts := replyTexts{
		func(id string) string { return c.loggedReplies(ctx, run, kind, obs.Session, id) },
		pane,
	}
	raw, broken := texts.reply(fr.ID)
	switch {
	case broken != nil:
		return false, c.tellFeatureRefusal(ctx, run, cfg, fr, prompt, string(raw), broken.Error())
	case raw == nil:
		if run.State == "running" {
			if line, hit := agent.UsageLimit(kind, paneScreen()); hit {
				return true, c.pauseForReviewerLimit(ctx, run, cfg, "", prompt.ID, line)
			}
		}
		return false, nil
	}
	err = c.RecordFeatureReviewRaw(ctx, run.ID, raw)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, errTreeChanged):
		return true, nil
	case errors.Is(err, workflow.ErrIncompleteEvidence):
		return false, c.tellFeatureRefusal(ctx, run, cfg, fr, prompt, string(raw), err.Error())
	case errors.Is(err, workflow.ErrConflict):
		return false, nil
	}
	return false, err
}

// tellFeatureRefusal tells the feature reviewer why its reply was refused, once
// per distinct reply, the way a task reviewer is told.
func (c *Controller) tellFeatureRefusal(ctx context.Context, run state.Run, cfg runConfig, fr *state.FeatureReview, prompt workflow.Effect, reply, reason string) error {
	sum := sha256.Sum256([]byte(reply))
	replyHash := hex.EncodeToString(sum[:])
	kind, name := cfg.agentFor(prompt)
	launchID := derive(prompt.ID, "rejection-"+replyHash)
	// Store the message and get admission first, so a failure of either leaves
	// the reply unclaimed and it is told on the next pass.
	message := fmt.Sprintf("Tandem rejected your review: %s. Correct the result and resend for this review. Do not edit source files.", tailOf(reason, 2000))
	hash, err := c.put(ctx, strings.Join(strings.Fields(message), " "))
	if err != nil {
		return err
	}
	if cfg.Collaboration != "" {
		if err := c.admitSourceScoped(ctx, run, cfg, launchID, "", "", kind, sourceID(prompt.ID), false); err != nil {
			if held(err) {
				return nil
			}
			return err
		}
	}
	claimed, err := c.d.State.ClaimFeatureReviewRefusal(ctx, fr.ID, replyHash)
	if err != nil || !claimed {
		return err
	}
	// The claim is made before typing. A crash or an ambiguous send must not
	// repeat a paid reviewer turn after a restart.
	_, err = c.d.Transport.Send(ctx, runner.Delivery{Kind: effectReviewPrompt, EffectID: launchID, AttemptID: prompt.AttemptID, PromptHash: hash, AgentKind: kind, SessionID: name})
	if runner.IsNotSent(err) {
		return c.d.State.ReleaseFeatureReviewRefusal(ctx, fr.ID, replyHash)
	}
	// The reviewer gets a fresh window to answer the rejection.
	if err := c.d.State.RestartFeatureReviewWindow(ctx, fr.ID); err != nil {
		return err
	}
	fr.AskedMS = 0
	return nil
}

// RecordFeatureReviewRaw records the reviewer's reply to the feature review,
// from the exact bytes it handed back. The reply must be one strict JSON result
// naming the run's open feature review and the patch and tree it was given.
// If the checkout no longer holds that tree the run pauses, as an acceptance
// does, and nothing is recorded.
func (c *Controller) RecordFeatureReviewRaw(ctx context.Context, runID string, raw []byte) error {
	result, err := decodeFeatureReply(raw)
	if err != nil {
		return err
	}
	run, cfg, err := c.load(ctx, runID)
	if err != nil {
		return err
	}
	fr, found, err := c.d.State.LatestFeatureReview(ctx, runID)
	if err != nil {
		return err
	}
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: feature review result: %s", workflow.ErrIncompleteEvidence, fmt.Sprintf(format, a...))
	}
	switch {
	case !found || fr.State != state.FeatureReviewOpen:
		return bad("run %s has no open feature review", runID)
	case result.JobID != fr.ID:
		return bad("it names review %s, not the open feature review %s", result.JobID, fr.ID)
	case result.AttemptID != featureReviewAttempt:
		return bad("attempt_id must be %q", featureReviewAttempt)
	}
	// The reply's identity and findings follow the per-task rules. That check
	// wants a 32 character attempt id, which this review has none of, so it
	// reads the reply with a stand-in the two sides share.
	stand := strings.Repeat("0", 32)
	checked := result
	checked.AttemptID = stand
	if err := workflow.ValidateReview(checked, workflow.Job{ID: fr.ID, AttemptID: stand, Kind: "reviewer", PatchHash: fr.PatchHash, TreeHash: fr.TreeHash}); err != nil {
		return err
	}
	if !featureReplyAllowed(run) {
		return fmt.Errorf("%w: run %s is %s (%s), so it takes no feature review result now", workflow.ErrConflict, run.ID, run.State, run.PauseCode)
	}
	if err := c.treeStillReviewed(ctx, run, cfg, fr.TreeHash); err != nil {
		return err
	}
	prompt, err := c.featurePromptOf(ctx, run.ID, fr)
	if err != nil {
		return err
	}
	resultHash, err := c.put(ctx, string(raw))
	if err != nil {
		return err
	}
	// One transaction completes the row, answers the prompt and moves the run,
	// so a crash leaves the same reply to be recorded again.
	return c.actOnFeatureReview(ctx, run, cfg, fr.ID, prompt, result.Status, resultHash)
}

// actOnFeatureReview ends the review with the reviewer's verdict and moves the
// run on from it.
func (c *Controller) actOnFeatureReview(ctx context.Context, run state.Run, cfg runConfig, reviewID string, prompt *workflow.Effect, status, resultHash string) error {
	settle := state.FeatureSettle{ReviewID: reviewID, To: status, ResultHash: resultHash, PromptTo: "acknowledged"}
	if prompt != nil {
		settle.PromptID = prompt.ID
	}
	switch status {
	case workflow.ReviewStatusChangesRequested, workflow.ReviewStatusFailed:
		// review_failed's exits all need a task attempt, which this review has
		// none of. The same pause as for findings has the exits that fit.
		settle.RunState, settle.PauseCode = "paused", pauseFeatureReview
		if err := c.d.State.SettleFeatureReview(ctx, settle); err != nil {
			return err
		}
		if run.State == "paused" && run.PauseCode == pauseReview {
			clearReviewerLimit(cfg.relay(), run.ID)
		}
		return nil
	}
	if prompt == nil {
		return fmt.Errorf("%w: the prompt of the feature review of run %s is not in the run", workflow.ErrConflict, run.ID)
	}
	tasks, err := c.d.State.RunTasks(ctx, run.ID)
	if err != nil {
		return err
	}
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	// The notice first, then one settle: it clears a review_unknown pause on the
	// prompt, so a run is never left paused with its notice queued.
	if err := c.queueFinalNotice(ctx, run.ID, prompt.ID, ids); err != nil {
		return err
	}
	if err := c.d.State.SettleFeatureReview(ctx, settle); err != nil {
		return err
	}
	if run.State == "paused" && run.PauseCode == pauseReview {
		clearReviewerLimit(cfg.relay(), run.ID)
	}
	return nil
}

func decodeFeatureReply(raw []byte) (workflow.ReviewResult, error) {
	var result workflow.ReviewResult
	if len(raw) > maxReviewBytes {
		return result, fmt.Errorf("%w: feature review result: larger than %d bytes", workflow.ErrIncompleteEvidence, maxReviewBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&result); err != nil {
		return result, fmt.Errorf("%w: feature review result: %v", workflow.ErrIncompleteEvidence, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return result, fmt.Errorf("%w: feature review result: expected one JSON object and nothing after it", workflow.ErrIncompleteEvidence)
	}
	return result, nil
}

// resendFeaturePrompt types a feature review's prompt again, for a run paused
// because its delivery ended unknown. It does nothing unless that is the pause
// and the review is still open.
func (c *Controller) resendFeaturePrompt(ctx context.Context, run state.Run) error {
	if run.State != "paused" || run.PauseCode != pauseReview {
		return nil
	}
	fr, found, err := c.d.State.LatestFeatureReview(ctx, run.ID)
	if err != nil || !found || fr.State != state.FeatureReviewOpen {
		return err
	}
	prompt, err := c.featurePromptOf(ctx, run.ID, fr)
	if err != nil || prompt == nil || prompt.State != "delivery_unknown" || run.PauseEffectID != prompt.ID {
		return err
	}
	// The new prompt gets a fresh window and a fresh refusal.
	if err := c.d.State.ClearFeatureReviewAsked(ctx, fr.ID); err != nil {
		return err
	}
	if err := c.d.State.RequeueEffect(ctx, prompt.ID); err != nil {
		return err
	}
	if err := c.d.State.SetRunState(ctx, run.ID, "running", ""); err != nil {
		return err
	}
	if cfg, err := c.config(ctx, run); err == nil {
		clearReviewerLimit(cfg.relay(), run.ID)
	}
	return nil
}
