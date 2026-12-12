package controller

// The review of the whole feature.
//
// After the last task of a run is accepted, the reviewer pane is asked for one
// review of everything the run built, judged against the codebase's own
// conventions. It is a run-level record (state.FeatureReview), not a task, an
// attempt or a job: it adds nothing to jobs, review_results or waivers, so the
// accepted tasks' evidence is untouched. Its prompt is found by its kind and its
// row. The prompt inherits the last accepted attempt's id from the accept event
// it derives from, and nothing here treats it as that attempt's review prompt.

import (
	"context"

	"github.com/emsnoel/tandem/internal/snapshot"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// wantsFeatureReview says whether the run's last acceptance asks for the
// feature review: the run opted in, has a base to compare with, reviews in a
// pane under protocol 2, and has no review that passed or was waived.
func (c *Controller) wantsFeatureReview(ctx context.Context, run state.Run, cfg runConfig) (bool, error) {
	if !cfg.FeatureReview || cfg.FeatureBase == "" || cfg.ReviewProtocol >= 3 || c.reviewMode(cfg) != paneRunnerKind {
		return false, nil
	}
	done, err := c.d.State.FeatureReviewDone(ctx, run.ID)
	return !done, err
}

// queueFeatureReview records the review of the tree as it is now and queues the
// prompt that asks for it. Both derive from the accept effect, so a repeat after
// a crash finds what the first pass made.
func (c *Controller) queueFeatureReview(ctx context.Context, run state.Run, cfg runConfig, accept workflow.Effect, tasks int) error {
	fr, err := c.featureReviewRow(ctx, run, cfg, derive(accept.ID, "feature-review"))
	if err != nil {
		return err
	}
	prompt, err := c.featurePromptHash(ctx, cfg, fr, tasks)
	if err != nil {
		return err
	}
	eff, err := c.d.State.InsertDerivedEffect(ctx, accept.ID, effectFeatureReviewPrompt, prompt)
	if err != nil {
		return err
	}
	return c.d.State.SetFeatureReviewPrompt(ctx, fr.ID, eff.ID)
}

// featureReviewRow is the review with this id, captured over the tree as it is
// now when it does not exist yet.
func (c *Controller) featureReviewRow(ctx context.Context, run state.Run, cfg runConfig, id string) (state.FeatureReview, error) {
	fr, found, err := c.d.State.GetFeatureReview(ctx, id)
	if err != nil || found {
		return fr, err
	}
	return c.captureFeature(ctx, run, cfg, id)
}

// featurePromptHash stores the prompt that asks for review fr. It reads the
// rendered patch one change at a time and keeps only the prefix the prompt
// shows, so a patch of any size queues a prompt. The changed files and their
// line counts come from every change.
func (c *Controller) featurePromptHash(ctx context.Context, cfg runConfig, fr state.FeatureReview, tasks int) (string, error) {
	raw, err := c.d.Artifacts.ReadAll(ctx, fr.PatchHash, 256<<20)
	if err != nil {
		return "", err
	}
	patch, err := snapshot.DecodePatch(raw)
	if err != nil {
		return "", err
	}
	var files []changedFile
	var head []byte
	// One byte past the limit is enough for the prompt to know it must cut.
	err = snapshot.EachRendered(ctx, c.d.Artifacts, patch, func(text []byte) error {
		files = append(files, changedFiles(string(text))...)
		if room := maxFeaturePatchBytes + 1 - len(head); room > 0 {
			head = append(head, text[:min(room, len(text))]...)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	data := featureReviewData{ID: fr.ID, PatchHash: fr.PatchHash, Tree: fr.TreeHash, Tasks: tasks, Root: cfg.Root,
		Files: files, Patch: string(head)}
	data.Carried = cfg.FeatureBaseCarried
	data.Resumed = len(cfg.FeatureBaseCarried) > 0
	if cfg.Settings != nil {
		data.Conventions = cfg.Settings.ReviewConventions
	}
	return c.put(ctx, featureReviewPrompt(data))
}

// captureFeature captures the tree now, whatever order the tasks ran in, diffs
// it against the build's start and stores the review's row.
func (c *Controller) captureFeature(ctx context.Context, run state.Run, cfg runConfig, id string) (state.FeatureReview, error) {
	tree, err := c.captureStart(ctx, cfg)
	if err != nil {
		return state.FeatureReview{}, err
	}
	base, err := snapshot.LoadManifest(ctx, c.d.Artifacts, cfg.FeatureBase)
	if err != nil {
		return state.FeatureReview{}, err
	}
	end, err := snapshot.LoadManifest(ctx, c.d.Artifacts, tree)
	if err != nil {
		return state.FeatureReview{}, err
	}
	patch, err := snapshot.Diff(base, end)
	if err != nil {
		return state.FeatureReview{}, err
	}
	patchHash, err := snapshot.StorePatch(ctx, c.d.Artifacts, patch)
	if err != nil {
		return state.FeatureReview{}, err
	}
	for _, h := range []string{cfg.FeatureBase, patchHash} {
		if err := c.d.State.AdoptArtifact(ctx, h); err != nil {
			return state.FeatureReview{}, err
		}
	}
	fr := state.FeatureReview{ID: id, RunID: run.ID, BaseHash: cfg.FeatureBase, TreeHash: tree, PatchHash: patchHash}
	return fr, c.d.State.InsertFeatureReview(ctx, fr)
}

// featurePromptOf is the prompt effect that asks for review fr, found by the
// id stored on its row. It never goes by attempt and reads no payload.
func (c *Controller) featurePromptOf(ctx context.Context, _ string, fr state.FeatureReview) (*workflow.Effect, error) {
	if fr.PromptEffectID == "" {
		return nil, nil
	}
	eff, err := c.d.State.GetEffect(ctx, fr.PromptEffectID)
	if err != nil {
		return nil, err
	}
	return &eff, nil
}

// featureReplyAllowed says whether a run is in a state that takes the review's
// reply: running, or paused for the review itself or for a prompt whose
// delivery was unknown.
func featureReplyAllowed(run state.Run) bool {
	switch run.State {
	case "running":
		return true
	case "paused":
		return run.PauseCode == pauseReview || run.PauseCode == pauseFeatureReview || run.PauseCode == workflow.PauseReviewFailed
	}
	return false
}
