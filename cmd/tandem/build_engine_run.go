package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/emsnoel/tandem/internal/artifact"
	"github.com/emsnoel/tandem/internal/controller"
	"github.com/emsnoel/tandem/internal/exitcode"
	"github.com/emsnoel/tandem/internal/paths"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// cmdBuildStartDurable starts a run.
func cmdBuildStartDurable(args []string) int {
	fs := flag.NewFlagSet("build start", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var f durableFlags
	f.register(fs)
	planPath := fs.String("plan", "", "absolute path of the plan")
	builder := fs.String("builder", "builder", "builder agent name")
	planner := fs.String("planner", "planner", "planner agent name")
	kind := fs.String("builder-kind", "", "the builder's agent kind (agy, claude, codex, copilot)")
	reviewer := fs.String("reviewer", "", "reviewer agent name: every review prompt goes to this pane (needs --reviewer-kind; default: the pane tandem-pair recorded in reviewer.json)")
	reviewerKind := fs.String("reviewer-kind", "", "the reviewer pane's agent kind (agy, claude, codex, copilot; needs --reviewer)")
	check := fs.String("check", "", "the project's check command")
	budget := fs.Int64("budget", 0, "input tokens one task may use; 0 is off")
	runBudget := fs.Int64("run-budget", 0, "input tokens the whole run may use; 0 is off")
	ctxLimit := fs.Int("context-limit", 0, "most bytes of prompt a builder is given for one task; 0 is the default of 24000")
	collab := fs.String("collaboration", "", "attach the run to an open collaboration (see tandem collaboration create)")
	delivery := fs.String("review-delivery", "", "how reviews come back: manual (default) or mailbox (direct handback; needs --collaboration and --acceptance-policy)")
	recoveryPath := fs.String("recovery-policy", "", "opt in to bounded recovery: one automatic repair per piece of work, then one decision (needs --collaboration)")
	policyPath := fs.String("acceptance-policy", "", "the two-stage acceptance policy file a mailbox run is pinned to")
	conventions := fs.String("conventions-file", "", "the conventions file the builder is asked to read, relative to the root")
	featureReview := fs.Bool("feature-review", false, "review the whole feature after the last task")
	extra := fs.String("prompt-extra", "", "the project's prompt_extra, the last text of every task prompt")
	rulingReview := fs.String("ruling-review", "", "the review whose objections --ruling overrules (needs --ruling)")
	ruling := fs.String("ruling", "", "the planner's ruling on that review, sent with every task (needs --ruling-review)")
	resumeOnly := fs.Bool("resume-only", false, "refuse unless a run exists to continue")
	resumeFrom := fs.String("resume-from", "", "start at the task an archived run of this plan stopped on, carrying the tasks it accepted: latest, or a run id")
	dry := fs.Bool("dry-run", false, "decide and print, write nothing")
	if err := fs.Parse(args); err != nil || *planPath == "" || f.root == "" || *ctxLimit < 0 || (*resumeOnly && *resumeFrom != "") {
		fmt.Fprintln(os.Stderr, "usage: tandem build start --plan FILE --root DIR --builder-kind KIND [--builder N] [--planner N] [--reviewer N --reviewer-kind KIND] [--check CMD] [--budget N] [--run-budget N] [--context-limit N] [--collaboration ID] [--review-delivery manual|mailbox] [--feature-review] [--acceptance-policy FILE] [--recovery-policy FILE] [--state-home DIR] [--resume-only | --resume-from latest|RUN] [--dry-run]\n"+
			"A run needs a reviewer pane: the one tandem-pair recorded in reviewer.json, or --reviewer with --reviewer-kind.")
		return exitcode.Usage
	}
	if err := validateReviewDelivery(*delivery, *collab, *policyPath); err != nil {
		fmt.Fprintln(os.Stderr, "tandem build start:", err)
		return exitcode.Usage
	}
	if *recoveryPath != "" && *collab == "" {
		fmt.Fprintln(os.Stderr, "tandem build start: --recovery-policy needs --collaboration: the repair allowance belongs to a collaboration's budget groups")
		return exitcode.Usage
	}
	if err := checkEngineSettings(f.root); err != nil {
		return fail(err)
	}
	if (*rulingReview != "") != (*ruling != "") || (*ruling != "" && strings.TrimSpace(*ruling) == "") ||
		(*rulingReview != "" && !reviewIDPattern.MatchString(*rulingReview)) {
		fmt.Fprintln(os.Stderr, "tandem build start: --ruling and --ruling-review go together: a review id like 20260913-101530-4821-19273, and a ruling that is not blank")
		return exitcode.Usage
	}
	relay := paths.Relay(f.root)
	if run, err := controller.ReadActiveRun(relay); err != nil {
		return fail(err)
	} else if run != nil {
		if *resumeOnly && *dry {
			return printJSON(map[string]any{"engine": "durable", "dry_run": true, "run_id": run.RunID})
		}
		if *resumeOnly {
			return cmdBuildTick([]string{"--root", f.root, "--state-home", f.home}, true)
		}
		finished, err := activeRunFinished(f, run.RunID)
		if err != nil {
			return fail(err)
		}
		if !finished {
			return fail(fmt.Errorf("a run (%s) is already active in %s; `tandem build recover` continues it, `tandem build stop` ends it", run.RunID, relay))
		}
		// A finished run is archived in place of the new one. A dry run
		// only says so.
		if *dry {
			fmt.Fprintf(os.Stderr, "tandem build: would archive finished run %s before starting\n", run.RunID)
		} else if err := archiveFinishedRun(f, run.RunID); err != nil {
			return fail(fmt.Errorf("finished run %s could not be archived, so no run was started: %w", run.RunID, err))
		} else {
			fmt.Fprintf(os.Stderr, "tandem build: archived finished run %s\n", run.RunID)
		}
	}
	// Refused before anything is created. The file is never read, so a broken
	// one gets the same answer. An active run returned above and ignores it.
	rec := paths.LegacyBuildRecord(relay)
	if _, err := os.Lstat(rec); err == nil {
		fmt.Fprintln(os.Stderr, "tandem build: the legacy engine is gone and this relay still holds its build record, so no run was started:", rec)
		printJSON(map[string]any{"legacy_build": rec})
		return exitcode.ManualGate
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	if *resumeOnly {
		return fail(errors.New("no run to continue"))
	}
	if *kind == "" {
		fmt.Fprintln(os.Stderr, "tandem build start: a run needs --builder-kind")
		return exitcode.Usage
	}
	// A kind with no adapter is refused before the run creates anything.
	if rc := refuseUnknownKind("--builder-kind", *kind); rc != exitcode.OK {
		return rc
	}
	req := controller.StartRequest{Root: f.root, PlanPath: *planPath, BuilderKind: *kind, BuilderSession: *builder,
		PlannerSession: *planner, CheckCommand: *check, TaskInputLimit: *budget, RunInputLimit: *runBudget, ContextLimit: *ctxLimit,
		Collaboration: *collab, ReviewDelivery: *delivery, ReviewProtocol: reviewProtocolFor(*delivery), AcceptancePolicyPath: *policyPath, RecoveryPolicyPath: *recoveryPath,
		ReviewerKind: *reviewerKind, ReviewerSession: *reviewer,
		ConventionsFile: *conventions, PromptExtra: *extra, Ruling: *ruling, RulingObjection: rulingObjection(relay, *rulingReview),
		FeatureReview: *featureReview, ResumeFrom: *resumeFrom}
	// The flags override the recorded pane. Without them the record decides,
	// and a missing or bad record needs a person to re-pair, not a new command.
	var err error
	if req.ReviewerKind, req.ReviewerSession, err = controller.RecordedReviewerPane(relay, req); err != nil {
		fmt.Fprintln(os.Stderr, "tandem build start:", err)
		if *reviewer != "" || *reviewerKind != "" {
			return exitcode.Usage
		}
		return exitcode.ManualGate
	}
	if rc := refuseUnknownKind("the reviewer pane's kind", req.ReviewerKind); rc != exitcode.OK {
		return rc
	}
	// controller.Start drops the limits for such a run. Say so once, here.
	if k := controller.UnmeasuredKind(req.BuilderKind, req.ReviewerKind); k != "" && (req.TaskInputLimit > 0 || req.RunInputLimit > 0) {
		fmt.Fprintf(os.Stderr, "tandem build start: this run has no input budget: tandem can't read %s's token usage yet (issue #113), and a limit it can't measure would pause the run before every review\n", k)
	}
	// Every task's first prompt is measured before anything exists, so a task
	// too large for the limit is refused here instead of pausing a new run.
	if err := controller.CheckTaskContext(req); errors.Is(err, workflow.ErrContextTooLarge) {
		fmt.Fprintln(os.Stderr, "tandem build:", err)
		return exitcode.ManualGate
	} else if err != nil {
		return fail(err)
	}
	if *dry {
		return printJSON(map[string]any{"engine": "durable", "dry_run": true})
	}
	// The kind is checked before anything is created.
	spec := transportSpec{Kind: *kind, Builder: *builder, Planner: *planner, Root: f.root, ReviewerKind: req.ReviewerKind, Reviewer: req.ReviewerSession}
	if _, err := durableTransport(spec); err != nil {
		return fail(err)
	}
	id, err := state.ResolveIdentity(f.root, f.home)
	if err != nil {
		return fail(err)
	}
	ctx := context.Background()
	st, err := state.Open(ctx, id.StateRoot)
	if err != nil {
		return fail(err)
	}
	defer st.Close()
	art, err := artifact.Open(id.StateRoot)
	if err != nil {
		return fail(err)
	}
	spec.Artifacts = art
	tr, err := durableTransport(spec)
	if err != nil {
		return fail(err)
	}
	c, err := controller.New(controller.Dependencies{State: st, Artifacts: art, Transport: tr, CheckExecutor: controller.NewCheckExecutor(art), Owner: cliOwner})
	if err != nil {
		return fail(err)
	}
	runID, err := c.Start(ctx, req)
	if errors.Is(err, controller.ErrCannotResume) {
		fmt.Fprintln(os.Stderr, "tandem build:", err)
		return exitcode.ManualGate
	}
	if err != nil {
		if runID != "" {
			if code, ok := gatedRun(ctx, st, runID); ok {
				fmt.Fprintln(os.Stderr, "tandem build:", err)
				printJSON(tickOut{RunID: runID, State: "paused", PauseCode: code})
				return exitcode.ManualGate
			}
			fmt.Fprintf(os.Stderr, "tandem build: run %s was created but could not finish starting: %v; `tandem build recover` continues it\n", runID, err)
			return exitcode.Internal
		}
		return fail(err)
	}
	out := map[string]any{"engine": "durable", "run_id": runID}
	if *resumeFrom != "" {
		if from, err := controller.RunResumedFrom(ctx, st, art, runID); err == nil && from != "" {
			out["resumed_from"] = from
			if carried, before, err := controller.RunResumeCounts(ctx, st, from, runID); err == nil {
				out["carried"] = carried
				out["accepted_before"] = before
			}
		}
	}
	return printJSON(out)
}

func cmdBuildStopDurable(args []string) int {
	fs := flag.NewFlagSet("build stop", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var f durableFlags
	f.register(fs)
	if err := fs.Parse(args); err != nil || f.root == "" {
		fmt.Fprintln(os.Stderr, "usage: tandem build stop --root DIR [--state-home DIR]")
		return exitcode.Usage
	}
	d, err := openDurable(f.root, f.home, false)
	if err != nil {
		return fail(err)
	}
	defer d.close()
	c, err := d.controller(noSend{})
	if err != nil {
		return fail(err)
	}
	ctx := context.Background()
	if err := c.Stop(ctx, d.run.RunID); err != nil {
		return fail(err)
	}
	run, err := d.st.GetRun(ctx, d.run.RunID)
	if err != nil {
		return fail(err)
	}
	return printJSON(tickOut{RunID: run.ID, State: run.State, PauseCode: run.PauseCode})
}

// gateCodes are the pause codes that need a person: the controller refused to
// go on rather than guess, and said why.
var gateCodes = map[string]bool{"plan_changed": true, "context_too_large": true, "memory_conflict": true, "context_incomplete": true}

// gatedRun reports whether the run is paused at one of those gates.
func gatedRun(ctx context.Context, st *state.Store, runID string) (string, bool) {
	run, err := st.GetRun(ctx, runID)
	if err != nil || run.State != "paused" || !gateCodes[run.PauseCode] {
		return "", false
	}
	return run.PauseCode, true
}

// rulingObjection is the first 40 lines of the review a ruling overrules, so
// the builder knows which steps the ruling covers. A missing review gives none.
func rulingObjection(relay, id string) string {
	if id == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(relay, "reviews", id+".md"))
	if err != nil {
		return ""
	}
	lines := strings.SplitAfter(string(b), "\n")
	if len(lines) > 40 {
		lines = lines[:40]
	}
	return strings.Join(lines, "")
}
