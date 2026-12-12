package controller

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/emsnoel/tandem/internal/workflow"
)

// Usage of the reviews that ran in the reviewer pane (#182). Each review
// starts a fresh conversation in the reviewer's pane, so its tokens are in that
// conversation's log, apart from the builder's. They are stored against the
// reviewer job and reported under the reviewer role.

// paneIDPattern is a herdr pane id. A transport that saw no conversation names
// the pane instead, and no log is filed under a pane id.
var paneIDPattern = regexp.MustCompile(`^w[0-9]+:p[A-Za-z0-9]+$`)

// collectReviews reads and stores usage for each pane review of the attempt
// whose prompt was sent.
func (c *Controller) collectReviews(ctx context.Context, cfg runConfig, att workflow.Attempt, effects []workflow.Effect, from, to time.Time) ([]string, error) {
	jobs, err := c.d.State.AttemptJobs(ctx, att.ID, "reviewer")
	if err != nil {
		return nil, err
	}
	var notes []string
	for _, job := range jobs {
		if job.RunnerKind != paneRunnerKind {
			continue
		}
		prompt, ok := reviewPromptFor(effects, att.ID, job.ID)
		if !ok {
			continue // never asked: nothing was used
		}
		session, err := c.reviewSession(ctx, cfg, prompt, job, from, to)
		if err != nil {
			return nil, err
		}
		src := jobLog{kind: cfg.ReviewerKind, session: session, label: fmt.Sprintf("review of attempt %d", att.Ordinal),
			missing: "no conversation was found for this review, so its log cannot be read"}
		n, err := c.collectJob(ctx, src, att, job, from, to)
		if err != nil {
			return nil, err
		}
		notes = append(notes, n...)
	}
	return notes, nil
}

// reviewPromptFor is the last review prompt of the attempt that reached the
// reviewer for this job. A prompt from before review protocol 3 names no job,
// so it stands for the attempt's pane review.
func reviewPromptFor(effects []workflow.Effect, attemptID, jobID string) (workflow.Effect, bool) {
	var found workflow.Effect
	ok := false
	for _, e := range effects {
		if e.Kind != effectReviewPrompt || e.AttemptID != attemptID || (e.JobID != "" && e.JobID != jobID) {
			continue
		}
		switch e.State {
		case "delivering", "acknowledged", "delivery_unknown":
			found, ok = e, true
		}
	}
	return found, ok
}

// reviewSession is the conversation a review ran in: the one the transport
// reported when it sent the prompt, else the one the review's start recorded,
// else the one whose log holds the prompt's nonce. "" when none is known.
func (c *Controller) reviewSession(ctx context.Context, cfg runConfig, prompt workflow.Effect, job workflow.Job, from, to time.Time) (string, error) {
	candidates := []string{c.sessionOfEffect(ctx, prompt)}
	start, found, err := c.d.State.ReviewStartFor(ctx, job.ID)
	if err != nil {
		return "", err
	}
	if found {
		candidates = append(candidates, start.ObservedSession, start.SessionID)
	}
	candidates = append(candidates, job.SessionID)
	for _, s := range candidates {
		if s != "" && !paneIDPattern.MatchString(s) {
			return s, nil
		}
	}
	// A search reads every log in the window, and a budget reads usage on
	// every tick, so a session found once is kept on the job.
	f, ok := c.d.UsageSource.(SessionFinder)
	if !ok || prompt.Nonce == "" {
		return "", nil
	}
	s, _ := f.SessionWith(ctx, cfg.ReviewerKind, prompt.Nonce, from, to)
	if s == "" || paneIDPattern.MatchString(s) {
		return "", nil
	}
	if err := c.d.State.SetJobSession(ctx, job.ID, "reviewer", s); err != nil && !errors.Is(err, workflow.ErrUnsupported) {
		return "", err
	}
	return s, nil
}
