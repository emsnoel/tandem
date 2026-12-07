package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/emsnoel/tandem/internal/workflow"
)

// GetRun reads one run.
func (s *Store) GetRun(ctx context.Context, id string) (Run, error) {
	var r Run
	var pause, pauseJob, pauseEffect sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT r.id,r.project_id,p.checkout_id,r.state,r.pause_code,r.plan_hash,r.config_hash,r.version,r.task_input_limit,r.run_input_limit,
		r.pause_generation,r.stop_generation,r.pause_job_id,r.pause_effect_id
		FROM runs r JOIN projects p ON p.id=r.project_id WHERE r.id=?`, id).
		Scan(&r.ID, &r.ProjectID, &r.CheckoutID, &r.State, &pause, &r.PlanHash, &r.ConfigHash, &r.Version, &r.TaskInputLimit, &r.RunInputLimit,
			&r.PauseGeneration, &r.StopGeneration, &pauseJob, &pauseEffect)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("%w: run %s does not exist", workflow.ErrConflict, id)
	}
	r.PauseCode, r.PauseJobID, r.PauseEffectID = pause.String, pauseJob.String, pauseEffect.String
	return r, err
}

// RunTasks lists a run's tasks in order with their dependencies and whether an
// attempt has been accepted.
func (s *Store) RunTasks(ctx context.Context, runID string) ([]TaskRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,ordinal,brief_hash,constraints_hash,spec_hash,accepted_attempt_id FROM tasks WHERE run_id=? ORDER BY ordinal`, runID)
	if err != nil {
		return nil, err
	}
	var out []TaskRow
	for rows.Next() {
		var t TaskRow
		var accepted sql.NullString
		if err := rows.Scan(&t.ID, &t.Ordinal, &t.BriefHash, &t.ConstraintsHash, &t.SpecHash, &accepted); err != nil {
			rows.Close()
			return nil, err
		}
		t.AcceptedAttemptID = accepted.String
		out = append(out, t)
	}
	rows.Close()
	for i := range out {
		deps, err := s.db.QueryContext(ctx, `SELECT predecessor_id FROM task_dependencies WHERE run_id=? AND task_id=? ORDER BY predecessor_id`, runID, out[i].ID)
		if err != nil {
			return nil, err
		}
		for deps.Next() {
			var d string
			if err := deps.Scan(&d); err != nil {
				deps.Close()
				return nil, err
			}
			out[i].DependsOn = append(out[i].DependsOn, d)
		}
		deps.Close()
	}
	return out, nil
}

// TaskAttempts lists every attempt of a task, oldest first.
func (s *Store) TaskAttempts(ctx context.Context, runID, taskID string) ([]workflow.Attempt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM attempts WHERE run_id=? AND task_id=? ORDER BY ordinal`, runID, taskID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	var out []workflow.Attempt
	for _, id := range ids {
		a, err := s.GetAttempt(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// SetRunState moves a run between running, paused, stopping and finished. A
// finished run stays finished, and nothing here archives one.
func (s *Store) SetRunState(ctx context.Context, runID, state, pauseCode string) error {
	switch state {
	case "running", "paused", "stopping", "finished":
	default:
		return fmt.Errorf("%w: SetRunState does not set %q", workflow.ErrInvalidTransition, state)
	}
	return s.setRunState(ctx, runID, state, pauseCode, "", "")
}

// SetRunPausedFor pauses a run for a cause that waits on one reviewer job and
// its prompt effect, so only that job's result can clear it. The pause counts
// as a new one unless the run is already paused for the same cause.
func (s *Store) SetRunPausedFor(ctx context.Context, runID, code, jobID, effectID string) error {
	return s.setRunState(ctx, runID, "paused", code, jobID, effectID)
}

func (s *Store) setRunState(ctx context.Context, runID, state, pauseCode, jobID, effectID string) error {
	return execRunState(ctx, s.db, runID, state, pauseCode, jobID, effectID)
}

func execRunState(ctx context.Context, db execer, runID, state, pauseCode, jobID, effectID string) error {
	// A change of state or pause code moves the run's version, so an event that
	// was checked against the old state cannot commit over the new one.
	res, err := db.ExecContext(ctx, `UPDATE runs SET
		version=version+CASE WHEN state<>? OR COALESCE(pause_code,'')<>COALESCE(?,'') THEN 1 ELSE 0 END,
		pause_generation=pause_generation+CASE WHEN ?='paused' AND (state<>'paused' OR COALESCE(pause_code,'')<>?) THEN 1 ELSE 0 END,
		stop_generation=stop_generation+CASE WHEN ?='stopping' AND state<>'stopping' THEN 1 ELSE 0 END,
		pause_job_id=?, pause_effect_id=?, state=?, pause_code=?
		WHERE id=? AND state NOT IN ('finished','archived')`,
		state, nullable(pauseCode), state, pauseCode, state, nullable(jobID), nullable(effectID), state, nullable(pauseCode), runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("%w: run %s does not exist or is finished", workflow.ErrConflict, runID)
	}
	return nil
}

// SetRunLimit persists one of a run's budget limits: scope "task" or "run", in
// input tokens as workflow.BudgetInput counts them, 0 for none. It changes
// nothing else.
func (s *Store) SetRunLimit(ctx context.Context, runID, scope string, limit int64) error {
	if limit < 0 {
		return fmt.Errorf("%w: a budget limit cannot be negative", workflow.ErrInvalidTransition)
	}
	var column string
	switch scope {
	case "task":
		column = "task_input_limit"
	case "run":
		column = "run_input_limit"
	default:
		return fmt.Errorf("%w: the budget scope is task or run, not %q", workflow.ErrInvalidTransition, scope)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE runs SET `+column+`=? WHERE id=?`, limit, runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: run %s does not exist", workflow.ErrConflict, runID)
	}
	return nil
}
