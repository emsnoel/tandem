package controller

import (
	"errors"
	"testing"
	"time"

	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/workflow"
)

// A builder that holds no task of the run has nothing to stop. Typing "The run
// was stopped" into it anyway started a turn on each stop, so an idle builder
// read as working and tandem-unpair refused it (#128). The stop completes
// without the message.
func TestAStopSendsNoCancelToABuilderThatHoldsNoTask(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.tr.sendErr = func(d runner.Delivery) error {
		if d.Kind == workflow.EffectBuilderDispatch {
			return runner.NotSent(errors.New("no herdr server is running"))
		}
		return nil
	}
	e.start()
	for i := 0; i < 6; i++ {
		e.tick()
		e.clk.advance(10 * time.Second)
	}
	if st, code := e.runState(); st != "paused" || code != "dispatch_failed" {
		t.Fatalf("setup: run is %s/%s", st, code)
	}
	e.tr.sendErr = nil
	if err := e.c.Stop(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if st, code := e.runState(); st != "paused" || code != "stopped" {
		t.Fatalf("the stop left the run %s/%s", st, code)
	}
	if got := e.delivered()[workflow.EffectCancel]; got != 0 {
		t.Errorf("%d cancel messages went to a builder that held no task", got)
	}
	for _, c := range e.effects(workflow.EffectCancel) {
		if c.State != "cancelled" {
			t.Errorf("cancel %s is %s, want cancelled", c.ID, c.State)
		}
	}
}
