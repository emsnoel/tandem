package controller

import (
	"context"
	"encoding/json"

	"github.com/emsnoel/tandem/internal/artifact"
	"github.com/emsnoel/tandem/internal/state"
)

// Agents names the agents a run was started with. The reviewer is empty for a
// run without a reviewer pane.
type Agents struct {
	BuilderKind, BuilderSession, PlannerKind, PlannerSession string
	ReviewerKind, ReviewerSession                            string
}

// RunAgents reads the agents a run was started with, so a caller can build a
// transport for that run before building its controller.
func RunAgents(ctx context.Context, st *state.Store, art *artifact.Store, runID string) (Agents, error) {
	cfg, err := storedConfig(ctx, st, art, runID)
	if err != nil {
		return Agents{}, err
	}
	return Agents{BuilderKind: cfg.BuilderKind, BuilderSession: cfg.BuilderSession, PlannerKind: cfg.PlannerKind, PlannerSession: cfg.PlannerSession,
		ReviewerKind: cfg.ReviewerKind, ReviewerSession: cfg.ReviewerSession}, nil
}

// RunPlan reads the plan file path and collaboration id a run was started
// with. Either is empty when the run's configuration holds none, as an older
// run's has no plan path.
func RunPlan(ctx context.Context, st *state.Store, art *artifact.Store, runID string) (plan, collaboration string, err error) {
	cfg, err := storedConfig(ctx, st, art, runID)
	if err != nil {
		return "", "", err
	}
	return cfg.PlanPath, cfg.Collaboration, nil
}

// RunResumedFrom is the run this one resumed, or "" for a run that started at
// the beginning of its plan.
func RunResumedFrom(ctx context.Context, st *state.Store, art *artifact.Store, runID string) (string, error) {
	cfg, err := storedConfig(ctx, st, art, runID)
	if err != nil {
		return "", err
	}
	return cfg.ResumedFrom, nil
}

// RunResumeCounts reports how many tasks runID started with accepted and how
// many tasks the run it resumed (from) had accepted.
func RunResumeCounts(ctx context.Context, st *state.Store, from, runID string) (carried, acceptedBefore int, err error) {
	carried, err = acceptedTaskCount(ctx, st, runID)
	if err != nil {
		return 0, 0, err
	}
	acceptedBefore, err = acceptedTaskCount(ctx, st, from)
	if err != nil {
		return 0, 0, err
	}
	return carried, acceptedBefore, nil
}

// acceptedTaskCount counts how many of runID's tasks have an accepted attempt.
func acceptedTaskCount(ctx context.Context, st *state.Store, runID string) (int, error) {
	tasks, err := st.RunTasks(ctx, runID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range tasks {
		if t.AcceptedAttemptID != "" {
			n++
		}
	}
	return n, nil
}

func storedConfig(ctx context.Context, st *state.Store, art *artifact.Store, runID string) (runConfig, error) {
	run, err := st.GetRun(ctx, runID)
	if err != nil {
		return runConfig{}, err
	}
	raw, err := art.ReadAll(ctx, run.ConfigHash, 1<<20)
	if err != nil {
		return runConfig{}, err
	}
	var cfg runConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return runConfig{}, err
	}
	return cfg, nil
}
