package controller

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/plan"
	"github.com/emsnoel/tandem/internal/runner"
	"github.com/emsnoel/tandem/internal/state"
	"github.com/emsnoel/tandem/internal/workflow"
)

// buildTask plays the builder for task n: the prompt is delivered, the builder
// acknowledges it, writes its file and hands back, and the check and review
// prompt follow.
func (e *cenv) buildTask(n int) workflow.Attempt {
	e.t.Helper()
	task := e.tasks()[n-1]
	e.tick()
	att := e.current(task.ID)
	e.mustSend(task.ID, workflow.EventBuilderStarted, "{}\n")
	e.work(n)
	e.settle(att)
	e.mustSend(task.ID, workflow.EventBuilderSubmitted, "{\"message\":\"done\"}\n")
	e.tick()
	return att
}

// acceptTask drives task n to acceptance.
func (e *cenv) acceptTask(n int) workflow.Attempt {
	e.t.Helper()
	att := e.buildTask(n)
	if err := e.review(att, workflow.ReviewStatusPassed); err != nil {
		e.t.Fatal(err)
	}
	e.tick()
	if got := e.tasks()[n-1].AcceptedAttemptID; got != att.ID {
		e.t.Fatalf("task %d was not accepted: %q", n, got)
	}
	return att
}

// stopAndArchive has the builder take the prompt it was sent last, then stops
// the run, ends its open jobs and archives it, as the pause note's steps do.
func (e *cenv) stopAndArchive(taskID string) string {
	e.t.Helper()
	e.tick()
	att := e.current(taskID)
	if eff := e.builderEffect(att); eff.State != "acknowledged" {
		e.mustSend(taskID, workflow.EventBuilderStarted, "{}\n")
		e.tr.set(eff.ID, runner.Observation{State: runner.ObsCompleted})
	}
	e.stopToPaused()
	if err := e.c.Recover(ctx, e.runID); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.ArchiveRun(ctx, e.runID); err != nil {
		e.t.Fatal(err)
	}
	return e.runID
}

func (e *cenv) readArtifact(hash string) string {
	e.t.Helper()
	raw, err := e.art.ReadAll(ctx, hash, 1<<20)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(raw)
}

func (e *cenv) resume(from string) (string, error) {
	e.t.Helper()
	id, err := e.c.Start(ctx, e.startRequest(func(r *StartRequest) { r.ResumeFrom = from }))
	if err == nil {
		e.runID = id
	}
	return id, err
}

func TestResumeStartsAtTheTaskTheRunStoppedOn(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	first := e.acceptTask(1)
	old := e.stopAndArchive("task-2")

	sends := len(e.tr.sends)
	run, err := e.resume(ResumeLatest)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if run == old {
		t.Fatal("the resume did not start a new run")
	}
	tasks := e.tasks()
	if tasks[0].AcceptedAttemptID != first.ID || tasks[1].AcceptedAttemptID != "" {
		t.Fatalf("carried %+v", tasks)
	}
	if from, err := RunResumedFrom(ctx, e.st, e.art, run); err != nil || from != old {
		t.Fatalf("resumed_from %q %v", from, err)
	}
	if as, _ := e.st.TaskAttempts(ctx, run, "task-1"); len(as) != 0 {
		t.Fatalf("the carried task got %d attempts in the new run", len(as))
	}
	e.tick()
	got := e.tr.sends[sends:]
	if len(got) != 1 || got[0].Kind != workflow.EffectBuilderDispatch || !strings.Contains(e.readArtifact(got[0].PromptHash), "Implement task 2 of 2") {
		t.Fatalf("the resumed run sent %+v", got)
	}

	second := e.buildTask(2)
	if err := e.review(second, workflow.ReviewStatusPassed); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if st, code := e.runState(); st != "finished" {
		t.Fatalf("run %s/%s", st, code)
	}
	ev, err := e.c.TeardownEvidence(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range ev.Tasks {
		if len(task.Unmet) != 0 {
			t.Fatalf("task %s lacks %v", task.ID, task.Unmet)
		}
	}
}

func TestResumeCarriesTheOpenFindingsOfATaskUnderRepair(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	att := e.buildTask(1)
	line := 1
	finding := workflow.Finding{Severity: workflow.SeverityHigh, Path: "work1.txt", Disposition: "open", Message: "the greeting has no full stop", StartLine: &line, EndLine: &line}
	if err := e.review(att, workflow.ReviewStatusChangesRequested, finding); err != nil {
		t.Fatal(err)
	}
	e.tick() // starts the repair
	old := e.stopAndArchive("task-1")

	if _, err := e.resume(old); err != nil {
		t.Fatalf("resume: %v", err)
	}
	e.tick()
	cur := e.current("task-1")
	if cur.Ordinal != 1 || cur.ParentAttemptID != "" {
		t.Fatalf("the resumed attempt %+v", cur)
	}
	prompt := e.readArtifact(cur.PacketHash)
	for _, want := range []string{"resumes run " + old, "asked for changes to attempt 1 of that run", "the greeting has no full stop", "work1.txt"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("the prompt lacks %q:\n%s", want, prompt)
		}
	}
}

func TestResumeRefusesWhatItCannotCarry(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	if _, err := e.resume(ResumeLatest); !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "no archived run") {
		t.Fatalf("no archived run: %v", err)
	}
	e.start()
	e.acceptTask(1)
	running := e.runID
	if _, err := e.resume(running); !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "only an archived run") {
		t.Fatalf("a running run: %v", err)
	}
	e.runID = running
	old := e.stopAndArchive("task-2")

	write(t, e.root, "stray.txt", "not the run's\n")
	if _, err := e.resume(ResumeLatest); !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "task-1 was accepted on") {
		t.Fatalf("a changed tree: %v", err)
	}
	if err := os.Remove(filepath.Join(e.root, "stray.txt")); err != nil {
		t.Fatal(err)
	}

	_, err := e.c.Start(ctx, e.startRequest(func(r *StartRequest) { r.ResumeFrom, r.CheckCommand = old, "make test" }))
	if !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "make test") {
		t.Fatalf("another check command: %v", err)
	}
	if _, err := e.resume("not-a-run"); !errors.Is(err, ErrCannotResume) {
		t.Fatalf("a bad id: %v", err)
	}
	if n, _ := e.st.CountRuns(ctx); n != 1 {
		t.Fatalf("a refused resume created a run: %d runs", n)
	}

	// The refusals created nothing, so the resume still goes through.
	if _, err := e.resume(ResumeLatest); err != nil {
		t.Fatalf("resume: %v", err)
	}
}

func TestResumeRefusesARunWhoseEvidenceNoLongerHolds(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	first := e.acceptTask(1)
	e.stopAndArchive("task-2")
	if _, err := e.raw().Exec(`DELETE FROM review_results WHERE attempt_id=?`, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.resume(ResumeLatest); !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "no longer has the evidence") {
		t.Fatalf("a missing review: %v", err)
	}
}

const threeTaskResumePlan = twoTaskPlan + "\n### Task 3: Third thing\n\nDo the third thing.\n"

func newEditableResumeEnv(t *testing.T, body string) *cenv {
	t.Helper()
	e := newCEnv(t)
	e.plan = filepath.Join(e.root, "resume-plan.md")
	write(t, e.root, ".gitignore", ".tandem-relay/\n/resume-plan.md\n")
	git(t, e.root, "add", ".gitignore")
	git(t, e.root, "commit", "-qm", "ignore the editable plan")
	e.editResumePlan(body)
	return e
}

func (e *cenv) editResumePlan(body string) {
	e.t.Helper()
	write(e.t, e.root, filepath.Base(e.plan), body)
}

const resumeFinding = "the greeting has no full stop"

func (e *cenv) stopWithFindings(n int) (string, workflow.Attempt) {
	e.t.Helper()
	att := e.buildTask(n)
	line := 1
	finding := workflow.Finding{Severity: workflow.SeverityHigh, Path: fmt.Sprintf("work%d.txt", n),
		Disposition: "open", Message: resumeFinding, StartLine: &line, EndLine: &line}
	if err := e.review(att, workflow.ReviewStatusChangesRequested, finding); err != nil {
		e.t.Fatal(err)
	}
	e.tick()
	old := e.stopAndArchive(att.TaskID)
	reviewed, err := e.st.GetAttempt(ctx, att.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return old, reviewed
}

func (e *cenv) resumeAndReadPrompt(from, taskID string, want ...string) string {
	e.t.Helper()
	if _, err := e.resume(from); err != nil {
		e.t.Fatalf("resume: %v", err)
	}
	prompt := e.readArtifact(e.current(taskID).PacketHash)
	for _, text := range want {
		if !strings.Contains(prompt, text) {
			e.t.Fatalf("the prompt lacks %q:\n%s", text, prompt)
		}
	}
	return prompt
}

func TestResumeAfterPlanEditCarriesUnchangedPrefix(t *testing.T) {
	t.Parallel()
	e := newEditableResumeEnv(t, threeTaskResumePlan)
	e.start()
	first := e.acceptTask(1)
	old, open := e.stopWithFindings(2)
	edited := strings.Replace(threeTaskResumePlan, "Do the second thing.", "Do the revised second thing.", 1)
	e.editResumePlan(edited)

	planHash, err := e.c.put(ctx, edited)
	if err != nil {
		t.Fatal(err)
	}
	var newTasks []state.TaskRow
	for _, spec := range plan.Import(edited).Specs {
		specHash, err := e.c.putJSON(ctx, spec)
		if err != nil {
			t.Fatal(err)
		}
		newTasks = append(newTasks, state.TaskRow{ID: spec.ID, SpecHash: specHash, DependsOn: spec.DependsOn})
	}
	file, err := ReadPlanFile(e.plan)
	if err != nil {
		t.Fatal(err)
	}
	rp, err := e.c.planResume(ctx, ResumeLatest, file.ResolvedPath, planHash, open.EndSnapshotHash, newTasks, resumeRules{CheckCommand: "true"})
	if err != nil || !slices.Equal(rp.Rebuilt, []string{"task-2"}) {
		t.Fatalf("rebuilt %v, error %v", rp.Rebuilt, err)
	}

	e.resumeAndReadPrompt(ResumeLatest, "task-2", resumeFinding, "The task's text changed since that attempt.",
		"Task 2 (task-2) is built again: its text changed since run "+old)
	tasks := e.tasks()
	if tasks[0].AcceptedAttemptID != first.ID || tasks[1].AcceptedAttemptID != "" || tasks[2].AcceptedAttemptID != "" {
		t.Fatalf("carried %+v", tasks)
	}
}

func TestResumeDropsFindingsWhenEarlierTaskChanged(t *testing.T) {
	t.Parallel()
	e := newEditableResumeEnv(t, threeTaskResumePlan)
	e.start()
	e.acceptTask(1)
	e.stopWithFindings(2)
	e.editResumePlan(strings.Replace(threeTaskResumePlan, "Do the first thing.", "Do the revised first thing.", 1))

	prompt := e.resumeAndReadPrompt(ResumeLatest, "task-1",
		"The findings of attempt 1 of task-2 were dropped because a task it depends on is built again.",
		"The tree holds attempt 1's work, which was not accepted.")
	if strings.Contains(prompt, resumeFinding) {
		t.Fatalf("dropped findings are still in the prompt:\n%s", prompt)
	}
	for _, task := range e.tasks() {
		if task.AcceptedAttemptID != "" {
			t.Fatalf("unexpectedly carried %+v", task)
		}
	}
}

func TestResumeDropsFindingsWhenDependencyNotCarried(t *testing.T) {
	t.Parallel()
	body := strings.Replace(twoTaskPlan, "### Task 1: First thing\n", "### Task 1: First thing\nDepends-On: task-2\n", 1)
	e := newEditableResumeEnv(t, body)
	e.start()
	e.acceptTask(2)
	e.stopWithFindings(1)
	e.editResumePlan(strings.Replace(body, "Do the second thing.", "Do the revised second thing.", 1))

	prompt := e.resumeAndReadPrompt(ResumeLatest, "task-2",
		"The findings of attempt 1 of task-1 were dropped because a task it depends on is built again.")
	if strings.Contains(prompt, resumeFinding) || e.tasks()[1].AcceptedAttemptID != "" {
		t.Fatalf("the run carried invalid evidence:\n%s", prompt)
	}
}

func TestResumeCarriesTasksWithLaterDependencies(t *testing.T) {
	t.Parallel()
	e := newEditableResumeEnv(t, dagPlan)
	e.start()
	dependency := e.acceptTask(3)
	dependent := e.acceptTask(2)
	e.stopAndArchive("render")
	e.editResumePlan(strings.Replace(dagPlan, "Render it.", "Render the receipt.", 1))

	e.resumeAndReadPrompt(ResumeLatest, "render")
	tasks := e.tasks()
	if tasks[1].AcceptedAttemptID != dependent.ID || tasks[2].AcceptedAttemptID != dependency.ID {
		t.Fatalf("carried %+v", tasks)
	}
}

func TestResumeDropsFindingsOfRemovedTask(t *testing.T) {
	t.Parallel()
	body := "# Greeting\n\n### Task 1: First thing\nTask-ID: a\n\nDo the first thing.\n"
	e := newEditableResumeEnv(t, body+"\n### Task 2: Second thing\nTask-ID: b\n\nDo the second thing.\n")
	e.start()
	first := e.acceptTask(1)
	e.stopWithFindings(2)
	e.editResumePlan(body + "\n### Task 2: Third thing\nTask-ID: c\n\nDo the third thing.\n")

	prompt := e.resumeAndReadPrompt(ResumeLatest, "c",
		"The findings of attempt 1 of b were dropped because its task was removed from the plan.",
		"The tree holds attempt 1's work, which was not accepted.")
	if strings.Contains(prompt, resumeFinding) || e.tasks()[0].AcceptedAttemptID != first.ID {
		t.Fatalf("unexpected evidence in resumed run:\n%s", prompt)
	}
}

func TestResumeLatestPicksNewestRunOfSameFile(t *testing.T) {
	t.Parallel()
	e := newEditableResumeEnv(t, threeTaskResumePlan)
	e.start()
	e.acceptTask(1)
	e.acceptTask(2)
	e.stopAndArchive("task-3")
	for _, name := range []string{"work1.txt", "work2.txt"} {
		if err := os.Remove(filepath.Join(e.root, name)); err != nil {
			t.Fatal(err)
		}
	}

	e.editResumePlan(strings.Replace(threeTaskResumePlan, "Do the second thing.", "Do the revised second thing.", 1))
	e.start()
	newestFirst := e.acceptTask(1)
	e.editResumePlan(threeTaskResumePlan)
	if accepted, err := e.previewResume(ResumeLatest); err != nil || len(accepted) != 0 {
		t.Fatalf("review while the source can change: accepted %v, error %v", accepted, err)
	}
	newest := e.stopAndArchive("task-2")
	if accepted, err := e.previewResume(ResumeLatest); err != nil || !slices.Equal(accepted, []string{"task-1"}) {
		t.Fatalf("review of the restored plan: accepted %v, error %v", accepted, err)
	}

	e.resumeAndReadPrompt(ResumeLatest, "task-2", "its text changed since run "+newest)
	if from, err := RunResumedFrom(ctx, e.st, e.art, e.runID); err != nil || from != newest {
		t.Fatalf("resumed_from %q, error %v", from, err)
	}
	if got := e.tasks()[0].AcceptedAttemptID; got != newestFirst.ID {
		t.Fatalf("carried attempt %q, want %q", got, newestFirst.ID)
	}
}

func (e *cenv) previewResume(from string) ([]string, error) {
	file, err := ReadPlanFile(e.plan)
	if err != nil {
		return nil, err
	}
	return ResumeAccepted(ctx, e.st, e.art, from, file)
}

func TestResumeKeepsOriginalPlanWhenSymlinkIsRetargeted(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	write(t, e.root, ".git/info/exclude", "/a.md\n/b.md\n/current.md\n")
	edited := strings.Replace(twoTaskPlan, "Do the second thing.", "Do the revised second thing.", 1)
	write(t, e.root, "a.md", twoTaskPlan)
	write(t, e.root, "b.md", edited)
	alias := filepath.Join(e.root, "current.md")
	if err := os.Symlink("a.md", alias); err != nil {
		t.Fatal(err)
	}
	e.plan = alias
	e.start()
	first := e.acceptTask(1)
	old := e.stopAndArchive("task-2")
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("b.md", alias); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{filepath.Join(e.root, "b.md"), alias} {
		e.plan = path
		for _, from := range []string{ResumeLatest, old} {
			if accepted, err := e.previewResume(from); err != nil || len(accepted) != 0 {
				t.Fatalf("review %s from %s: accepted %v, error %v", path, from, accepted, err)
			}
			if _, err := e.resume(from); !errors.Is(err, ErrCannotResume) {
				t.Fatalf("resume %s from %s: %v", path, from, err)
			}
		}
	}

	e.plan = filepath.Join(e.root, "a.md")
	e.editResumePlan(edited)
	e.resumeAndReadPrompt(ResumeLatest, "task-2", "its text changed since run "+old)
	if got := e.tasks()[0].AcceptedAttemptID; got != first.ID {
		t.Fatalf("carried attempt %q, want %q", got, first.ID)
	}
}

func TestResumePlanPathFollowsSymlinkBeforeParent(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	parent := t.TempDir()
	nested := filepath.Join(parent, "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(e.root, ".git", "plan-link")
	if err := os.Symlink(nested, link); err != nil {
		t.Fatal(err)
	}
	// Both interpretations name valid plans with different contents.
	write(t, e.root, ".git/plan.md", twoTaskPlan)
	write(t, parent, "plan.md", threeTaskResumePlan)
	e.plan = link + "/../plan.md"
	e.start()
	if got := len(e.tasks()); got != 3 {
		t.Fatalf("started %d tasks, want 3 from the symlink target's parent", got)
	}
	first := e.acceptTask(1)
	old := e.stopAndArchive("task-2")
	edited := strings.Replace(threeTaskResumePlan, "Do the second thing.", "Do the revised second thing.", 1)
	write(t, parent, "plan.md", edited)
	if accepted, err := e.previewResume(ResumeLatest); err != nil || !slices.Equal(accepted, []string{"task-1"}) {
		t.Fatalf("review of the edited plan: accepted %v, error %v", accepted, err)
	}
	e.resumeAndReadPrompt(ResumeLatest, "task-2", "its text changed since run "+old)
	if got := e.tasks()[0].AcceptedAttemptID; got != first.ID {
		t.Fatalf("carried attempt %q, want %q", got, first.ID)
	}
}

func TestReadPlanFileRequiresSearchPermissionBeforeParent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "plan.md", twoTaskPlan)
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(locked, 0o700); err != nil {
			t.Error(err)
		}
	})
	path := locked + "/../plan.md"
	if os.Geteuid() == 0 {
		t.Skip("root can traverse directories without search permission")
	}
	if err := CheckPlan(path); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("CheckPlan(%q) = %v, want permission error", path, err)
	}
}

func TestOpenedPlanPathSurvivesAliasRetarget(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "original.md", twoTaskPlan)
	write(t, dir, "replacement.md", threeTaskResumePlan)
	alias := filepath.Join(dir, "current.md")
	if err := os.Symlink("original.md", alias); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(alias)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want, err := filepath.EvalSymlinks(filepath.Join(dir, "original.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := resolvedPlanPath(f); err != nil || got != want {
		t.Fatalf("opened plan path = %q, %v; want %q", got, err, want)
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("replacement.md", alias); err != nil {
		t.Fatal(err)
	}
	got, err := resolvedPlanPath(f)
	if err == nil && got == want {
		return
	}
	// Without procfs, Linux must reject the retargeted path because it
	// resolves to a different file from the one already open.
	if runtime.GOOS != "linux" || err == nil || !strings.Contains(err.Error(), "no longer matches its resolved path") {
		t.Fatalf("retargeted plan path = %q, %v; want %q or an identity error without procfs", got, err, want)
	}
}

func TestResumeRelativePlanPathsUseTheCallerDirectory(t *testing.T) {
	e := newCEnv(t)
	write(t, e.root, ".gitignore", ".tandem-relay/\n/a/\n/b/\n")
	git(t, e.root, "add", ".gitignore")
	git(t, e.root, "commit", "-qm", "ignore both plans")
	for _, dir := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(e.root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	edited := strings.Replace(twoTaskPlan, "Do the second thing.", "Do the revised second thing.", 1)
	write(t, e.root, "a/plan.md", twoTaskPlan)
	write(t, e.root, "b/plan.md", edited)

	t.Chdir(filepath.Join(e.root, "a"))
	e.plan = "plan.md"
	e.start()
	first := e.acceptTask(1)
	old := e.stopAndArchive("task-2")

	t.Chdir(filepath.Join(e.root, "b"))
	for _, from := range []string{ResumeLatest, old} {
		if _, err := e.resume(from); !errors.Is(err, ErrCannotResume) {
			t.Fatalf("resume %s from the other directory: %v", from, err)
		}
	}

	t.Chdir(filepath.Join(e.root, "a"))
	write(t, e.root, "a/plan.md", edited)
	e.resumeAndReadPrompt(old, "task-2", "its text changed since run "+old)
	if got := e.tasks()[0].AcceptedAttemptID; got != first.ID {
		t.Fatalf("carried attempt %q, want %q", got, first.ID)
	}
}

func TestResumeFindsRunOfSameFileAfterEdit(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"latest", "explicit"} {
		t.Run(mode, func(t *testing.T) {
			e := newEditableResumeEnv(t, twoTaskPlan)
			e.start()
			first := e.acceptTask(1)
			old := e.stopAndArchive("task-2")
			e.editResumePlan(strings.Replace(twoTaskPlan, "Do the second thing.", "Do the revised second thing.", 1))

			from := ResumeLatest
			if mode == "explicit" {
				from = old
			}
			e.resumeAndReadPrompt(from, "task-2", "its text changed since run "+old)
			if got := e.tasks()[0].AcceptedAttemptID; got != first.ID {
				t.Fatalf("carried attempt %q, want %q", got, first.ID)
			}
		})
	}
}

func TestResumeEditedTrackedPlanRefusesOnTree(t *testing.T) {
	t.Parallel()
	e := newCEnv(t)
	e.start()
	e.acceptTask(1)
	e.stopAndArchive("task-2")
	e.editResumePlan(strings.Replace(twoTaskPlan, "Do the second thing.", "Do the revised second thing.", 1))

	if _, err := e.resume(ResumeLatest); !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "the files in the checkout are not the ones run") {
		t.Fatalf("a tracked plan edit: %v", err)
	}
}
