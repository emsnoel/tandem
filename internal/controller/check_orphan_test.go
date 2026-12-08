package controller

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/emsnoel/tandem/internal/workflow"
)

// openJobs lists the run's jobs that ArchiveRun counts as open.
func (e *cenv) openJobs() []string {
	e.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(e.stRoot, "state.sqlite"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT j.kind||':'||j.state FROM jobs j JOIN attempts a ON a.id=j.attempt_id
		WHERE a.run_id=? AND j.state IN ('pending','running','cancelling','unknown')`, e.runID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// startCheckThenCrash allocates a check job for the attempt the way
// runCheckEffect does, then never finishes it: the process that ran it died.
func (e *cenv) startCheckThenCrash(att workflow.Attempt) string {
	e.t.Helper()
	req, err := StartCheck(ctx, e.st, e.art, CheckSpec{AttemptID: att.ID, InputHash: att.EndSnapshotHash, Root: e.root, Command: "true"})
	if err != nil {
		e.t.Fatal(err)
	}
	return req.JobID
}

// A controller that died while a check ran left that check's job running.
// The next pass runs the check again; it ends the dead one first, so the
// finished run can be archived (#166).
func TestARerunCheckEndsTheCheckADeadControllerLeftRunning(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	e.tick()
	att := e.submit("task-1", 1)
	att = e.current("task-1")
	dead := e.startCheckThenCrash(att)
	e.tick() // the check runs again
	job, found, err := e.st.GetJob(ctx, dead)
	if err != nil || !found {
		t.Fatalf("job %s: found=%v err=%v", dead, found, err)
	}
	if job.State != "cancelled" {
		t.Fatalf("the dead check's job is %s, want cancelled", job.State)
	}
	if err := e.review(att, workflow.ReviewStatusPassed); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.passTask(2, 0)
	if state, _ := e.runState(); state != "finished" {
		t.Fatalf("run is %s", state)
	}
	if open := e.openJobs(); len(open) != 0 {
		t.Fatalf("a finished run holds open jobs: %v", open)
	}
	if err := e.st.ArchiveRun(ctx, e.runID); err != nil {
		t.Fatalf("archive: %v", err)
	}
}

// A finished run has nothing left to wait for. Recover ends every job it
// still holds open, of any kind, so the archive refusal's own advice works
// (#166).
func TestRecoverEndsEveryOpenJobOfAFinishedRun(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	e.passTask(1, 0)
	e.passTask(2, 0)
	if state, _ := e.runState(); state != "finished" {
		t.Fatalf("run is %s", state)
	}
	e.startCheckThenCrash(e.current("task-2"))
	if err := e.st.ArchiveRun(ctx, e.runID); !errors.Is(err, workflow.ErrBusy) {
		t.Fatalf("setup: archive with an open check job: %v", err)
	}
	if err := e.c.Recover(ctx, e.runID); err != nil {
		t.Fatal(err)
	}
	if open := e.openJobs(); len(open) != 0 {
		t.Fatalf("after recover the finished run still holds %v", open)
	}
	if err := e.st.ArchiveRun(ctx, e.runID); err != nil {
		t.Fatalf("recover must leave a finished run archivable: %v", err)
	}
}
