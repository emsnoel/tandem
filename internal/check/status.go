package check

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const (
	runningFile = "check-running.json"
	lastFile    = "check-last.json"
)

// Running is the check that is in progress. The check pane labels itself from
// this file alone, because it cannot ask the run while a tick holds it. Kind is
// "task" or "baseline"; the task fields are empty or 0 for a baseline.
type Running struct {
	Kind       string `json:"kind"`
	AttemptID  string `json:"attempt_id"`
	TaskID     string `json:"task_id"`
	Command    string `json:"command"`
	LogPath    string `json:"log_path"`
	TaskNumber int    `json:"task_number"`
	TaskCount  int    `json:"task_count"`
	Attempt    int    `json:"attempt"`
	StartedMS  int64  `json:"started_ms"`
}

// Finished is the outcome of the last check. LogPath is the path Running
// named, which ties the result to the check a pane follows.
type Finished struct {
	Kind       string `json:"kind"`
	AttemptID  string `json:"attempt_id"`
	LogPath    string `json:"log_path"`
	Passed     bool   `json:"passed"`
	ExitCode   int    `json:"exit_code"`
	ElapsedMS  int64  `json:"elapsed_ms"`
	FinishedMS int64  `json:"finished_ms"`
}

// Begin records that a check is running. A failure to write is swallowed: the
// status never decides a check.
func Begin(relay string, r Running) {
	_ = writeJSON(filepath.Join(relay, runningFile), r)
}

// End removes the running record and writes the last result. Errors are
// swallowed for the same reason as in Begin.
func End(relay string, f Finished) {
	_ = os.Remove(filepath.Join(relay, runningFile))
	_ = writeJSON(filepath.Join(relay, lastFile), f)
}

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
