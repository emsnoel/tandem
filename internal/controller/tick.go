package controller

import (
	"context"
	"errors"

	"github.com/emsnoel/tandem/internal/agent"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// Run pause codes the controller sets beyond the workflow's.
const (
	pauseSourceMutated = "source_mutated"
	pauseWriterUnknown = "writer_unknown"
	pauseRepairs       = "repairs_exhausted"
	pauseDispatch      = "dispatch_failed"
	pauseReview        = "review_unknown"
	// pauseFeatureReview is a run whose review of the whole feature found
	// problems. The planner finishes it anyway or appends fix tasks.
	pauseFeatureReview = "feature_review"
	pauseStopped       = "stopped"
	pausePlanChanged   = "plan_changed"
	pauseContext       = "context_too_large"
	pauseMemory        = "memory_conflict"
	pauseIncomplete    = "context_incomplete"
	pauseAgentExited   = "agent_exited"
	pauseNoReviewer    = "no_reviewer"
	// pauseAgentUnsupported is a run whose stored builder or reviewer kind has
	// no adapter, such as a kind tandem no longer supports.
	pauseAgentUnsupported = "agent_unsupported"
)

// externalKinds are delivered to an agent through the transport; the rest are
// local steps the controller performs itself.
var externalKinds = []string{workflow.EffectBuilderDispatch, effectReviewPrompt, effectFeatureReviewPrompt, effectVerifyPrompt, effectNotify, workflow.EffectCancel}

var internalKinds = []string{workflow.EffectCheckDispatch, workflow.EffectReviewDispatch, workflow.EffectCreateRepairAttempt, workflow.EffectAdvanceRun}

const (
	maxMailboxPerTick = 100
	maxSettlePasses   = 12
)

// Tick makes one bounded pass over a run: it ingests queued builder messages,
// advances whatever local steps are ready, and delivers at most one external
// effect. It returns when it has nothing more it can do right now. It needs
// the writer lease; a controller that does not hold it gets ErrNotWriter.
func (c *Controller) Tick(ctx context.Context, runID string) error {
	run, err := c.d.State.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.State == "finished" {
		return nil
	}
	// Renew first: a controller that was idle past its TTL, with nobody else
	// having taken over, is still the writer. Anyone else, or a fence other than
	// the one this controller was given, is not.
	held := c.fence(run.CheckoutID)
	if held == 0 {
		// A new process of the same logical controller resumes the lease it
		// already holds; any other owner, or a lease being reconciled, is not it.
		if lease, err := c.d.State.LeaseState(ctx, run.CheckoutID); err == nil && lease.Owner == c.owner && lease.State == "owned" {
			held = lease.Fence
			c.setFence(run.CheckoutID, held)
		}
	}
	if err := c.d.State.RenewLease(ctx, run.CheckoutID, c.owner, held, leaseTTL); err != nil || held == 0 {
		if run.State == "paused" {
			return nil // nothing to drive, and no writer to protect
		}
		if err != nil && !errors.Is(err, state.ErrStaleFence) {
			return err
		}
		return ErrNotWriter
	}
	// Usage is collected after every pass, settlement, pause and stop among
	// them, budgets or not; only what is new in each log is read.
	return errors.Join(c.pass(ctx, runID), c.collectAfter(ctx, runID))
}

func (c *Controller) pass(ctx context.Context, runID string) error {
	run, cfg, err := c.load(ctx, runID)
	if err != nil {
		return err
	}
	mailErr := c.processMailbox(ctx, run, cfg)
	if rerr := c.continueAfterHandback(ctx, runID); rerr != nil {
		mailErr = errors.Join(mailErr, rerr)
	}
	if run, err = c.d.State.GetRun(ctx, runID); err != nil {
		return errors.Join(mailErr, err)
	}
	// A staged review result is applied here, not by the mailbox. A run that
	// was paused when this pass began applies it and schedules nothing more
	// until the next pass, even if applying it cleared the pause.
	// A recovery policy handles a paused run's failure before anything else is
	// scheduled: it repairs once or escalates once, and may let the run go on.
	if rerr := c.recoverPaused(ctx, run, cfg); rerr != nil {
		mailErr = errors.Join(mailErr, rerr)
	}
	if run, err = c.d.State.GetRun(ctx, runID); err != nil {
		return errors.Join(mailErr, err)
	}
	wasPaused := run.State == "paused"
	if rerr := c.reconcileReviews(ctx, run, cfg); rerr != nil {
		mailErr = errors.Join(mailErr, rerr)
	}
	if rerr := c.readPaneReviews(ctx, run, cfg); rerr != nil {
		mailErr = errors.Join(mailErr, rerr)
	}
	if rerr := c.sendReviewRejections(ctx, run, cfg); rerr != nil {
		mailErr = errors.Join(mailErr, rerr)
	}
	if rerr := c.clearBudgetBlock(ctx, run, cfg); rerr != nil {
		mailErr = errors.Join(mailErr, rerr)
	}
	if wasPaused {
		return mailErr
	}
	if run, err = c.d.State.GetRun(ctx, runID); err != nil {
		return errors.Join(mailErr, err)
	}
	switch run.State {
	case "stopping":
		return errors.Join(mailErr, c.tickStopping(ctx, run, cfg))
	case "paused", "finished":
		return mailErr
	}
	// A kind with no adapter cannot be typed into. An older tandem may already
	// have delivered this run's prompts, but this tick delivers nothing more: the
	// run waits for a person, and a paused run is left as it is.
	if agent.FirstUnsupported(cfg.BuilderKind, cfg.ReviewerKind) != "" {
		return errors.Join(mailErr, c.d.State.SetRunState(ctx, run.ID, "paused", pauseAgentUnsupported))
	}
	// A run an older tandem started has no reviewer pane in its pinned
	// configuration, and the builder never reviews. It waits for a person
	// rather than sending a review prompt to no agent.
	if cfg.ReviewerSession == "" {
		return errors.Join(mailErr, c.d.State.SetRunState(ctx, run.ID, "paused", pauseNoReviewer))
	}

	// The watch runs whatever the steps returned, so a step that keeps failing
	// cannot hold the clock off. It does nothing for a run that is not running.
	return errors.Join(mailErr, c.step(ctx, run, cfg), c.watchSilence(ctx, runID, cfg))
}

// step settles the run's local steps, then delivers at most one external effect.
func (c *Controller) step(ctx context.Context, run state.Run, cfg runConfig) error {
	for i := 0; i < maxSettlePasses; i++ {
		progressed, err := c.settle(ctx, run, cfg)
		if err != nil {
			return err
		}
		if !progressed {
			break
		}
		if run, err = c.d.State.GetRun(ctx, run.ID); err != nil {
			return err
		}
		if run.State != "running" {
			return nil
		}
	}
	if err := c.hook(c.hooks.beforeDeliver); err != nil {
		return err
	}
	return c.deliver(ctx, run, cfg, externalKinds)
}

func (c *Controller) load(ctx context.Context, runID string) (state.Run, runConfig, error) {
	run, err := c.d.State.GetRun(ctx, runID)
	if err != nil {
		return run, runConfig{}, err
	}
	cfg, err := c.config(ctx, run)
	return run, cfg, err
}

// settle advances every local step that is ready and reports whether anything
// changed. Acceptance, repair and the next task's start live here; check and
// review dispatch are effects processed below.
func (c *Controller) settle(ctx context.Context, run state.Run, cfg runConfig) (bool, error) {
	a, err := c.drive(ctx, run, cfg)
	if err != nil {
		return a, err
	}
	b, err := c.processInternal(ctx, run, cfg)
	if err != nil {
		return a || b, err
	}
	d, err := c.runDirectReviews(ctx, run, cfg)
	return a || b || d, err
}

// drive takes the next step of the task being worked on. That is the unfinished
// task that already has an attempt, if there is one, and otherwise the first
// task in plan order whose dependencies are all accepted: the plan's order
// breaks ties, and its dependencies decide what may start.
func (c *Controller) drive(ctx context.Context, run state.Run, cfg runConfig) (bool, error) {
	tasks, err := c.d.State.RunTasks(ctx, run.ID)
	if err != nil {
		return false, err
	}
	accepted := map[string]bool{}
	for _, t := range tasks {
		accepted[t.ID] = t.AcceptedAttemptID != ""
	}
	var next *state.TaskRow
	var attempts []workflow.Attempt
	for i := range tasks {
		t := tasks[i]
		if accepted[t.ID] {
			continue
		}
		as, err := c.d.State.TaskAttempts(ctx, run.ID, t.ID)
		if err != nil {
			return false, err
		}
		if len(as) > 0 {
			next, attempts = &tasks[i], as
			break
		}
		if next == nil && ready(t, accepted) {
			next, attempts = &tasks[i], nil
		}
	}
	if next == nil {
		return false, nil
	}
	t := *next
	var cur *workflow.Attempt
	for i := range attempts {
		if attempts[i].Current {
			cur = &attempts[i]
		}
	}
	switch {
	case len(attempts) == 0:
		if hold, err := c.holdForBudget(ctx, run, cfg, t.ID); err != nil || hold {
			return false, err
		}
		snap, err := c.freshStart(ctx, cfg)
		if err != nil {
			return false, err
		}
		return true, c.startAttempt(ctx, run, cfg, t, 1, "", snap, repairContext{})
	case cur == nil:
		// Superseded by a repair whose new attempt is still to be created.
		return false, nil
	case cur.Version == 0 && cur.Implementation == workflow.ImplementationPending:
		return true, c.ensureStarted(ctx, run, cfg, *cur)
	case cur.Implementation == workflow.ImplementationSubmitted:
		return c.advanceSubmitted(ctx, run, cfg, *cur)
	}
	return false, nil
}

// ready reports whether every task t depends on has been accepted.
func ready(t state.TaskRow, accepted map[string]bool) bool {
	for _, d := range t.DependsOn {
		if !accepted[d] {
			return false
		}
	}
	return true
}

func (c *Controller) freshStart(ctx context.Context, cfg runConfig) (string, error) {
	return c.captureStart(ctx, cfg)
}
