package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/emsnoel/tandem/internal/artifact"
	"github.com/emsnoel/tandem/internal/controller"
	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/paths"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/vcs"
	"github.com/emsnoel/tandem/internal/workflow"
)

// scopeList collects repeated --waive flags.
type scopeList []string

func (s *scopeList) String() string     { return strings.Join(*s, ",") }
func (s *scopeList) Set(v string) error { *s = append(*s, v); return nil }

// cmdBuildAcceptDurable records the planner's waivers. A run has no
// "accept everything": each requirement being overruled is named, with a
// reason, and bound to the tree the planner examined. Acceptance itself still
// happens on the next tick, from persisted evidence.
func cmdBuildAcceptDurable(args []string) int {
	fs := flag.NewFlagSet("build accept", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var f durableFlags
	f.register(fs)
	task := fs.String("task", "", "the task whose requirement is waived: its number, as 3 or task-3, or its id")
	because := fs.String("because", "", "why the planner overrules it")
	featureReview := fs.Bool("feature-review", false, "finish a run paused with feature_review, without fixing what the review found")
	var scopes scopeList
	fs.Var(&scopes, "waive", "check, review or implementation; repeat for each requirement overruled")
	usage := func(msg string) int {
		if msg != "" {
			fmt.Fprintln(os.Stderr, "tandem build accept:", msg)
		}
		fmt.Fprintln(os.Stderr, `usage: tandem build accept [--root DIR] --task N|task-N|ID --waive check|review|implementation [--waive ...] --because "why"
       tandem build accept [--root DIR] --feature-review --because "why"`)
		return exitcode.Usage
	}
	if err := fs.Parse(args); err != nil {
		return usage("")
	}
	if *featureReview {
		if *task != "" || len(scopes) > 0 {
			return usage("--feature-review finishes the run and takes no --task or --waive")
		}
		if strings.TrimSpace(*because) == "" {
			return usage("--because needs a reason")
		}
		return acceptFeatureReview(f, *because)
	}
	if *task == "" {
		return usage("")
	}
	if len(scopes) == 0 {
		return usage("a run is accepted by evidence; to overrule a requirement name it with --waive")
	}
	if strings.TrimSpace(*because) == "" {
		return usage("--because needs a reason")
	}
	for _, s := range scopes {
		if s != "check" && s != "review" && s != "implementation" {
			return usage(fmt.Sprintf("--waive %q is not check, review or implementation", s))
		}
	}
	if f.root == "" {
		wd, _ := os.Getwd()
		top, err := vcs.Toplevel(wd)
		if err != nil {
			return usage("not inside a git checkout; pass --root")
		}
		f.root = top
	}
	d, err := openDurable(f.root, f.home, false)
	if err != nil {
		return fail(err)
	}
	defer d.close()
	taskID, err := controller.ResolveTask(controller.RunDir(paths.Relay(f.root), d.run.RunID), *task)
	if errors.Is(err, controller.ErrNoSuchTask) {
		return usage(err.Error())
	}
	if err != nil {
		return fail(err)
	}
	c, err := d.controller(noSend{})
	if err != nil {
		return fail(err)
	}
	for _, s := range scopes {
		if err := c.Waive(context.Background(), d.run.RunID, taskID, s, *because, "planner"); err != nil {
			return fail(err)
		}
	}
	return printJSON(map[string]any{"run_id": d.run.RunID, "task": taskID, "waived": []string(scopes)})
}

// (controller/review_pane.go); this records one by hand.
func cmdBuildReviewRecord(args []string) int {
	fs := flag.NewFlagSet("build review-record", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var f durableFlags
	f.register(fs)
	file := fs.String("result", "", "file holding the review result; standard input when empty or -")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: tandem build review-record [--root DIR] [--result FILE] [--state-home DIR]")
		return exitcode.Usage
	}
	var src io.Reader = os.Stdin
	if *file != "" && *file != "-" {
		fh, err := os.Open(*file)
		if err != nil {
			return fail(err)
		}
		defer fh.Close()
		src = fh
	}
	raw, err := io.ReadAll(io.LimitReader(src, maxReviewResult+1))
	if err != nil {
		return fail(err)
	}
	if len(raw) > maxReviewResult {
		return fail(errors.New("review result is larger than 1 MiB"))
	}
	if f.root == "" {
		wd, _ := os.Getwd()
		top, err := vcs.Toplevel(wd)
		if err != nil {
			return fail(errors.New("not inside a git checkout; pass --root"))
		}
		f.root = top
	}
	d, err := openDurable(f.root, f.home, false)
	if err != nil {
		return fail(err)
	}
	defer d.close()
	// The reviewer's pane is observed, never sent to: a result is taken only once
	// its pane has finished.
	ctx := context.Background()
	ag, err := controller.RunAgents(ctx, d.st, d.art, d.run.RunID)
	if err != nil {
		return fail(err)
	}
	tr, err := runTransport(ag, f.root, d.art)
	if err != nil {
		return fail(err)
	}
	c, err := d.controller(tr)
	if err != nil {
		return fail(err)
	}
	if _, err := c.RecordReviewRaw(ctx, d.run.RunID, raw); err != nil {
		return fail(err)
	}
	return printJSON(map[string]any{"run_id": d.run.RunID, "status": "recorded"})
}

// dispatchOf says how an attempt's task prompt got on, from its latest
// builder dispatch: "sent" once the transport accepted it (it holds a receipt,
// or the builder acknowledged it), "pending" while it waits or is retried,
// "failed" when its last attempt failed, "unknown" when it may have been sent,
// and "" when the attempt has none.
func dispatchOf(ctx context.Context, st *state.Store, effects []workflow.Effect, attemptID string) (string, error) {
	for i := len(effects) - 1; i >= 0; i-- {
		e := effects[i]
		if e.AttemptID != attemptID || e.Kind != workflow.EffectBuilderDispatch {
			continue
		}
		switch e.State {
		case "acknowledged":
			return "sent", nil
		case "delivering":
			if _, ok, err := st.EffectReceiptHash(ctx, e.ID); err != nil || ok {
				return "sent", err
			}
			return "pending", nil
		case "delivery_unknown":
			return "unknown", nil
		default: // pending, failed, cancelled
			return e.State, nil
		}
	}
	return "", nil
}

// dispatchFailure is why the run's last failed effect could not be sent, or ""
// when none kept a reason or it cannot be read. A pane whose turn ended at once
// gave what it showed, so the planner can see a rejected model without reading
// the pane. A fact that cannot be read is dropped, never an error: status is
// read-only and must work on a damaged record.
func dispatchFailure(ctx context.Context, st *state.Store, art *artifact.Store, runID string) string {
	effects, err := st.RunEffects(ctx, runID)
	if err != nil {
		return ""
	}
	for i := len(effects) - 1; i >= 0; i-- {
		if effects[i].State != "failed" {
			continue
		}
		hash, ok, err := st.EffectNotSentReason(ctx, effects[i].ID)
		if err != nil || !ok {
			return ""
		}
		b, err := art.ReadAll(ctx, hash, 1<<20)
		if err != nil {
			return ""
		}
		var r struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &r) != nil {
			return ""
		}
		return clip(clean(r.Error), 2000)
	}
	return ""
}
