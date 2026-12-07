package state

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/emsnoel/tandem/internal/workflow"
)

func TestFeatureReviewInsertIsIdempotentAndCompletesOnlyFromOpen(t *testing.T) {
	s := openStore(t, newRoot(t))
	sd := seedProjectRunTaskAttempt(t, s, 0)
	base, tree, patch, result := sd.artifact(t, "base"), sd.artifact(t, "tree"), sd.artifact(t, "feature patch"), sd.artifact(t, "result")
	f := FeatureReview{ID: "fr1", RunID: sd.RunID, BaseHash: base, TreeHash: tree, PatchHash: patch}
	for i := 0; i < 2; i++ {
		if err := s.InsertFeatureReview(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if n := sd.count(t, "feature_reviews"); n != 1 {
		t.Fatalf("%d rows after a repeated insert", n)
	}
	got, ok, err := s.LatestFeatureReview(ctx, sd.RunID)
	if err != nil || !ok || got.ID != "fr1" || got.State != FeatureReviewOpen {
		t.Fatalf("latest %+v %v %v", got, ok, err)
	}
	if err := s.CompleteFeatureReview(ctx, "fr1", FeatureReviewChangesRequested, result, ""); err != nil {
		t.Fatal(err)
	}
	got, _, _ = s.GetFeatureReview(ctx, "fr1")
	if got.State != FeatureReviewChangesRequested || got.ResultHash != result || got.CompletedMS == 0 {
		t.Fatalf("completed %+v", got)
	}
	if err := s.CompleteFeatureReview(ctx, "fr1", FeatureReviewPassed, result, ""); !errors.Is(err, workflow.ErrConflict) {
		t.Fatalf("a second completion: %v", err)
	}
	if done, _ := s.FeatureReviewDone(ctx, sd.RunID); done {
		t.Fatal("changes_requested counts as done")
	}
}

func TestSettleFeatureReviewChangesReviewPromptAndRunTogether(t *testing.T) {
	s := openStore(t, newRoot(t))
	sd := seedProjectRunTaskAttempt(t, s, 0)
	base, tree, patch, result := sd.artifact(t, "base"), sd.artifact(t, "tree"), sd.artifact(t, "feature patch"), sd.artifact(t, "result")
	if err := s.InsertFeatureReview(ctx, FeatureReview{ID: "fr1", RunID: sd.RunID, BaseHash: base, TreeHash: tree, PatchHash: patch}); err != nil {
		t.Fatal(err)
	}
	sd.exec(t, `PRAGMA foreign_keys=OFF`)
	sd.exec(t, `INSERT INTO effects(id,run_id,source_event_id,kind,payload_hash,nonce,state,available_ms,created_ms) VALUES(?,?,?,'feature_review_prompt',?,?,'delivering',1,1)`,
		hexID(960), sd.RunID, hexID(961), sd.StartHash, hexID(962))
	sd.exec(t, `PRAGMA foreign_keys=ON`)
	effectState := func() string {
		var st string
		sd.exec(t, `SELECT 1`)
		if err := s.db.QueryRowContext(ctx, `SELECT state FROM effects WHERE id=?`, hexID(960)).Scan(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	runState := func() string {
		run, err := s.GetRun(ctx, sd.RunID)
		if err != nil {
			t.Fatal(err)
		}
		return run.State + "/" + run.PauseCode
	}
	before := runState()
	settle := FeatureSettle{ReviewID: "fr1", To: FeatureReviewChangesRequested, ResultHash: result, PromptID: hexID(960), PromptTo: "acknowledged", RunState: "paused", PauseCode: "feature_review"}
	if err := s.SettleFeatureReview(ctx, settle); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.GetFeatureReview(ctx, "fr1"); got.State != FeatureReviewChangesRequested || effectState() != "acknowledged" || runState() != "paused/feature_review" {
		t.Fatalf("review %s, prompt %s, run %s", got.State, effectState(), runState())
	}
	// The review is no longer open: a second settle changes none of the three.
	sd.exec(t, `UPDATE effects SET state='delivering' WHERE id=?`, hexID(960))
	again := settle
	again.To, again.RunState, again.PauseCode = FeatureReviewPassed, "running", ""
	if err := s.SettleFeatureReview(ctx, again); !errors.Is(err, workflow.ErrConflict) {
		t.Fatalf("a second settle: %v", err)
	}
	if got, _, _ := s.GetFeatureReview(ctx, "fr1"); got.State != FeatureReviewChangesRequested || effectState() != "delivering" || runState() != "paused/feature_review" {
		t.Fatalf("review %s, prompt %s, run %s (started %s)", got.State, effectState(), runState(), before)
	}
}

func TestSetFeatureReviewPromptIsIdempotentAndConflictsOnAnotherID(t *testing.T) {
	s := openStore(t, newRoot(t))
	sd := seedProjectRunTaskAttempt(t, s, 0)
	base, tree, patch := sd.artifact(t, "base"), sd.artifact(t, "tree"), sd.artifact(t, "feature patch")
	if err := s.InsertFeatureReview(ctx, FeatureReview{ID: "fr1", RunID: sd.RunID, BaseHash: base, TreeHash: tree, PatchHash: patch}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.SetFeatureReviewPrompt(ctx, "fr1", "eff1"); err != nil {
			t.Fatal(err)
		}
	}
	if got, _, _ := s.GetFeatureReview(ctx, "fr1"); got.PromptEffectID != "eff1" {
		t.Fatalf("prompt id %q", got.PromptEffectID)
	}
	if err := s.SetFeatureReviewPrompt(ctx, "fr1", "eff2"); !errors.Is(err, workflow.ErrConflict) {
		t.Fatalf("a different id: %v", err)
	}
}

func TestSettleFeatureReviewKeepsAPauseItIsAlreadyIn(t *testing.T) {
	setup := func(t *testing.T) (*Store, *seed) {
		s := openStore(t, newRoot(t))
		sd := seedProjectRunTaskAttempt(t, s, 0)
		base, tree, patch := sd.artifact(t, "base"), sd.artifact(t, "tree"), sd.artifact(t, "feature patch")
		if err := s.InsertFeatureReview(ctx, FeatureReview{ID: "fr1", RunID: sd.RunID, BaseHash: base, TreeHash: tree, PatchHash: patch}); err != nil {
			t.Fatal(err)
		}
		sd.exec(t, `PRAGMA foreign_keys=OFF`)
		sd.exec(t, `INSERT INTO effects(id,run_id,source_event_id,kind,payload_hash,nonce,state,available_ms,created_ms) VALUES(?,?,?,'feature_review_prompt',?,?,'delivering',1,1)`,
			hexID(960), sd.RunID, hexID(961), sd.StartHash, hexID(962))
		sd.exec(t, `PRAGMA foreign_keys=ON`)
		return s, sd
	}
	read := func(t *testing.T, s *Store, sd *seed) (gen, version int, effect, prompt string) {
		var eff sql.NullString
		if err := s.db.QueryRowContext(ctx, `SELECT pause_generation,version,pause_effect_id FROM runs WHERE id=?`, sd.RunID).Scan(&gen, &version, &eff); err != nil {
			t.Fatal(err)
		}
		if err := s.db.QueryRowContext(ctx, `SELECT state FROM effects WHERE id=?`, hexID(960)).Scan(&prompt); err != nil {
			t.Fatal(err)
		}
		return gen, version, eff.String, prompt
	}
	t.Run("a run paused on the prompt is left as it was", func(t *testing.T) {
		s, sd := setup(t)
		sd.exec(t, `UPDATE runs SET state='paused', pause_code='review_unknown', pause_effect_id=?, pause_generation=pause_generation+1, version=version+1 WHERE id=?`, hexID(960), sd.RunID)
		gen, version, effect, _ := read(t, s, sd)
		err := s.SettleFeatureReview(ctx, FeatureSettle{ReviewID: "fr1", To: FeatureReviewSuperseded, PromptID: hexID(960), PromptTo: "cancelled", RunState: "paused", PauseCode: "review_unknown"})
		if err != nil {
			t.Fatal(err)
		}
		g, v, e, p := read(t, s, sd)
		if g != gen || v != version || e != effect || p != "cancelled" {
			t.Fatalf("generation %d->%d, version %d->%d, effect %q->%q, prompt %s", gen, g, version, v, effect, e, p)
		}
	})
	t.Run("a running run still pauses", func(t *testing.T) {
		s, sd := setup(t)
		gen, _, _, _ := read(t, s, sd)
		err := s.SettleFeatureReview(ctx, FeatureSettle{ReviewID: "fr1", To: FeatureReviewChangesRequested, PromptID: hexID(960), PromptTo: "acknowledged", RunState: "paused", PauseCode: "feature_review"})
		if err != nil {
			t.Fatal(err)
		}
		if g, _, _, _ := read(t, s, sd); g != gen+1 {
			t.Fatalf("pause_generation %d -> %d, want +1", gen, g)
		}
	})
}

func TestClaimFeatureReviewRefusalRemembersEveryDistinctReply(t *testing.T) {
	s := openStore(t, newRoot(t))
	sd := seedProjectRunTaskAttempt(t, s, 0)
	base, tree, patch, result := sd.artifact(t, "base"), sd.artifact(t, "tree"), sd.artifact(t, "feature patch"), sd.artifact(t, "result")
	if err := s.InsertFeatureReview(ctx, FeatureReview{ID: "fr1", RunID: sd.RunID, BaseHash: base, TreeHash: tree, PatchHash: patch}); err != nil {
		t.Fatal(err)
	}
	claim := func(hash string, want bool) {
		t.Helper()
		got, err := s.ClaimFeatureReviewRefusal(ctx, "fr1", hash)
		if err != nil || got != want {
			t.Fatalf("claim(%q) = %v, %v; want %v", hash, got, err, want)
		}
	}
	a, b, c := hash64("reply a"), hash64("reply b"), hash64("reply c")
	claim(a, true)
	claim(b, true)
	claim(a, false)
	claim(b, false)
	if err := s.ReleaseFeatureReviewRefusal(ctx, "fr1", a); err != nil {
		t.Fatal(err)
	}
	claim(a, true)
	if err := s.MarkFeatureReviewAsked(ctx, "fr1"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearFeatureReviewAsked(ctx, "fr1"); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.GetFeatureReview(ctx, "fr1"); err != nil || got.AskedMS != 0 {
		t.Fatalf("after ClearFeatureReviewAsked: %+v %v", got, err)
	}
	claim(b, true)
	if err := s.CompleteFeatureReview(ctx, "fr1", FeatureReviewFailed, "", result); err != nil {
		t.Fatal(err)
	}
	claim(c, false)
}
