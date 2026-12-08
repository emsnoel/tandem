package controller

import (
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/workflow"
)

// A builder whose pane settled while background work it started keeps its turn
// open. Herdr reports idle, and the transport reports running and background.
var withBackground = runner.Observation{State: runner.ObsRunning, Background: true, StateSeq: 5}

// backgroundBuilder leaves a run whose started builder is held open by
// background work.
func (e *cenv) backgroundBuilder() workflow.Effect {
	e.t.Helper()
	eff := e.startedBuilder(runner.ObsRunning)
	e.tr.set(eff.ID, withBackground)
	e.tick()
	return eff
}

// backgroundPaused leaves a run paused as builder_background.
func (e *cenv) backgroundPaused() workflow.Effect {
	e.t.Helper()
	eff := e.backgroundBuilder()
	e.watch(SilenceWindow + time.Minute)
	e.wantRun("paused", pauseBuilderBackground)
	return eff
}

func TestBackgroundBuilderPausesTheRunWithoutReminders(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.backgroundBuilder()
	sends := len(e.tr.sends)
	e.watch(SilenceWindow - time.Minute)
	e.wantRun("running", "")
	e.watch(2 * time.Minute)
	e.wantRun("paused", pauseBuilderBackground)
	if len(e.reminders()) != 0 || len(e.tr.sends) != sends {
		t.Fatalf("a background-held builder was typed into: reminders=%d sends=%+v", len(e.reminders()), e.tr.sends[sends:])
	}
}

func TestRunningBuilderWithoutBackgroundNeverPauses(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.startedBuilder(runner.ObsRunning)
	e.watch(2 * SilenceWindow)
	e.wantRun("running", "")
}

// Going from background-held to settled restarts the silence clock, so the idle
// window starts from then.
func TestBackgroundThenIdleRestartsTheClock(t *testing.T) {
	remindersOff(t)
	e := newCEnv(t)
	eff := e.backgroundBuilder()
	e.watch(SilenceWindow - 2*time.Minute)
	e.tr.set(eff.ID, runner.Observation{State: runner.ObsCompleted, StateSeq: withBackground.StateSeq})
	e.watch(3 * time.Minute)
	e.wantRun("running", "")
	e.watch(SilenceWindow)
	e.wantRun("paused", pauseBuilderSilent)
}

func TestRecoverKeepsBackgroundPauseWhileBackgroundRuns(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.backgroundPaused()
	if err := e.c.Recover(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	e.wantRun("paused", pauseBuilderBackground)
}

// A handback queued while background work runs pauses as builder_background
// after SilenceWindow; recovering while background work remains keeps the
// pause, and recovering once the pane is settled clears it and applies the
// held handback.
func TestRecoverAppliesQueuedHandbackOnceBackgroundEnds(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	eff := e.backgroundBuilder()
	task := e.tasks()[0]
	e.work(1)
	e.queueClaimed(task.ID, workflow.EventBuilderSubmitted, "{\"message\":\"done\"}\n")
	e.watch(SilenceWindow + time.Minute)
	e.wantRun("paused", pauseBuilderBackground)
	if got := e.current(task.ID).Implementation; got != workflow.ImplementationRunning {
		t.Fatalf("handback applied while background work ran: %s", got)
	}
	if err := e.c.Recover(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	e.wantRun("paused", pauseBuilderBackground)
	if got := e.current(task.ID).Implementation; got != workflow.ImplementationRunning {
		t.Fatalf("handback applied on recover while background work ran: %s", got)
	}

	e.tr.set(eff.ID, runner.Observation{State: runner.ObsCompleted, StateSeq: 6})
	if err := e.c.Recover(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	e.wantRun("running", "")
	if got := e.current(task.ID).Implementation; got != workflow.ImplementationSubmitted {
		t.Fatalf("the held handback was not applied after recover: %s", got)
	}
	if got := e.delivered()[effectReviewPrompt]; got != 1 {
		t.Fatalf("review prompts = %d, want 1", got)
	}
}

func TestLateHandbackContinuesBackgroundRun(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	eff := e.backgroundPaused()
	e.tr.set(eff.ID, runner.Observation{State: runner.ObsCompleted, StateSeq: 7})
	task := e.tasks()[0]
	e.work(1)
	e.queueClaimed(task.ID, workflow.EventBuilderSubmitted, "{\"message\":\"done\"}\n")
	e.tick()
	e.wantRun("running", "")
	if got := e.current(task.ID).Implementation; got != workflow.ImplementationSubmitted {
		t.Fatalf("the handback was not applied: %s", got)
	}
}
