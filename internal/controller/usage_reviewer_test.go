package controller

import (
	"strings"
	"testing"

	"github.com/emsnoel/tandem/internal/rollout"
	"github.com/emsnoel/tandem/internal/workflow"
)

// A pane review runs in the reviewer's own conversation, so its tokens are
// counted as the reviewer's and kept apart from the builder's (#182).
func TestUsageCountsAPaneReviewersOwnSession(t *testing.T) {
	t.Parallel()
	e, src := usageEnv(t)
	e.start()
	finding := workflow.Finding{Severity: "high", Path: "work1.txt", Disposition: "open", Message: "wrong"}
	att := e.requestChanges("task-1", 1, finding)
	bs := e.sessionOf(att)
	rs := "session-" + e.reviewPromptOf(att).ID[:6]
	src.streams[bs] = []rollout.Stream{stream(bs, "", ev(bs, 2, 100, 40, 5))}
	src.streams[rs] = []rollout.Stream{stream(rs, "", ev(rs, 2, 300, 100, 20), ev(rs, 3, 60, 0, 4))}

	rep, err := e.c.UsageReport(ctx, e.runID, true)
	if err != nil {
		t.Fatal(err)
	}
	b, r := rep.ByRole["builder"], rep.ByRole["reviewer"]
	if b.Input == nil || *b.Input != 100 || r.Input == nil || *r.Input != 360 || *r.Output != 24 || *rep.Total.Input != 460 {
		t.Fatalf("builder %+v reviewer %+v total %+v", b, r, rep.Total)
	}
	if r.Completeness != workflow.UsageComplete {
		t.Errorf("a reviewer whose log was read is complete: %+v", r)
	}
	for _, n := range rep.Notes {
		if strings.Contains(n, "not in this run figure") {
			t.Errorf("the reviewer was counted, so the report must not say it was left out: %v", rep.Notes)
		}
	}
	var reviewerRecords int
	for _, rec := range rep.Records {
		if rec.Role == "reviewer" {
			reviewerRecords++
			if rec.Provider != "claude" && rec.Provider != "codex" {
				t.Errorf("a reviewer record names the reviewer's kind: %+v", rec)
			}
		}
	}
	if reviewerRecords != 2 {
		t.Errorf("%d reviewer records, want 2: %+v", reviewerRecords, rep.Records)
	}
	if !containsCall(src.calls, rs) {
		t.Errorf("the reviewer's session was never read: %v", src.calls)
	}
}

// With no session from the transport, the review's conversation is the one
// whose log holds its prompt's nonce.
func TestUsageFindsAPaneReviewBySessionSearch(t *testing.T) {
	t.Parallel()
	e, src := usageEnv(t)
	e.tr.noSession = true
	src.prompts = map[string]string{}
	e.start()
	att := e.requestChanges("task-1", 1, workflow.Finding{Severity: "high", Path: "work1.txt", Disposition: "open", Message: "wrong"})
	prompt := e.reviewPromptOf(att)
	src.prompts[prompt.Nonce] = "found-review"
	src.streams["found-review"] = []rollout.Stream{stream("found-review", "", ev("found-review", 2, 70, 0, 7))}

	rep, err := e.c.UsageReport(ctx, e.runID, false)
	if err != nil {
		t.Fatal(err)
	}
	if r := rep.ByRole["reviewer"]; r.Input == nil || *r.Input != 70 {
		t.Fatalf("reviewer %+v notes %v", r, rep.Notes)
	}
	// A search reads every log, so the session it found is kept on the job.
	jobs, err := e.st.AttemptJobs(ctx, att.ID, "reviewer")
	if err != nil || len(jobs) == 0 || jobs[len(jobs)-1].SessionID != "found-review" {
		t.Errorf("the found session was not kept: %+v %v", jobs, err)
	}
}

// A review whose conversation cannot be found is a gap that says so, not zero.
func TestUsageReviewWithNoSessionIsAGap(t *testing.T) {
	t.Parallel()
	e, _ := usageEnv(t)
	e.tr.noSession = true
	e.start()
	e.requestChanges("task-1", 1, workflow.Finding{Severity: "high", Path: "work1.txt", Disposition: "open", Message: "wrong"})

	rep, err := e.c.UsageReport(ctx, e.runID, false)
	if err != nil {
		t.Fatal(err)
	}
	if r := rep.ByRole["reviewer"]; r.Completeness != workflow.UsageUnavailable || r.Input != nil {
		t.Fatalf("reviewer %+v", r)
	}
	if !strings.Contains(strings.Join(rep.Notes, " "), "review") {
		t.Errorf("the gap names the review: %v", rep.Notes)
	}
}

func containsCall(calls []string, session string) bool {
	for _, c := range calls {
		if strings.HasSuffix(c, "/"+session) {
			return true
		}
	}
	return false
}

// The whole-feature review has no job to count its tokens against, so the
// report says they are missing rather than leaving the reader to assume all
// reviews are in the reviewer figure.
func TestUsageSaysTheFeatureReviewIsNotCounted(t *testing.T) {
	t.Parallel()
	e, _ := usageEnv(t)
	e.startFeature()
	e.acceptAll()
	e.tick()
	if p, _ := e.featurePrompt(); p.State == "pending" {
		t.Fatalf("the feature review prompt was never sent: %+v", p)
	}
	rep, err := e.c.UsageReport(ctx, e.runID, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(rep.Notes, " "), "whole-feature review") {
		t.Errorf("notes %v", rep.Notes)
	}
}

// A budget limits the builder's work. A review whose log cannot be read is
// reported as unknown but never pauses a budgeted run.
func TestBudgetIgnoresTheReviewersTokens(t *testing.T) {
	t.Parallel()
	e, src := usageEnv(t)
	e.startLimited(0, 1000)
	e.tick()
	att := e.current("task-1")
	e.spend(src, att, 400)
	e.mustSend("task-1", workflow.EventBuilderStarted, "{}\n")
	e.work(1)
	e.settle(att)
	e.mustSend("task-1", workflow.EventBuilderSubmitted, "{\"message\":\"done\"}\n")
	e.tick()
	if err := e.review(att, workflow.ReviewStatusPassed); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if as, _ := e.st.TaskAttempts(ctx, e.runID, "task-2"); len(as) != 1 {
		t.Fatalf("an unread review log held the next task: run %s", e.pause())
	}
	if r := e.mustReport(t).ByRole["reviewer"]; r.Completeness != workflow.UsageUnavailable {
		t.Errorf("the report still shows the review as unknown: %+v", r)
	}
}

func (e *cenv) mustReport(t *testing.T) UsageReport {
	t.Helper()
	rep, err := e.c.UsageReport(ctx, e.runID, false)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}
