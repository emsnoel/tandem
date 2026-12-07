package main

import (
	"strings"
	"testing"
)

// A feature prompt whose delivery failed pauses the run review_unknown, like one
// with no reply. Status reads only the review row, so both show it as open and
// the note offers recover and accept.
func TestStatusForAFeaturePromptThatCouldNotBeDelivered(t *testing.T) {
	e := newCLI(t)
	seedFeature(t, e, true)
	d, err := openDurable(e.root, e.home, false)
	if err != nil {
		t.Fatal(err)
	}
	db := rawDB(t, &durable{root: e.root, home: e.home})
	if _, err := db.Exec(`UPDATE effects SET state='failed' WHERE kind='feature_review_prompt'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	d.close()
	_, out, _ := e.sub("status", "--json")
	got := oneJSON(t, out)
	if got["feature_review"] != "open" || got["pause_code"] != "review_unknown" {
		t.Fatalf("status %v", got)
	}
	reason, _ := got["pause_reason"].(string)
	if !strings.Contains(reason, "whole feature") {
		t.Fatalf("pause reason %q", reason)
	}
}

// A tree that changed during the feature review pauses the run source_mutated
// with the review still open. Status marks it changed, so the note points at
// recover and not at the task resume.
func TestStatusForASourceMutatedPauseDuringTheFeatureReview(t *testing.T) {
	e := newCLI(t)
	run := seedFeature(t, e, true)
	db := rawDB(t, &durable{root: e.root, home: e.home})
	if _, err := db.Exec(`UPDATE runs SET state='paused', pause_code='source_mutated' WHERE id=?`, run); err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, out, _ := e.sub("status", "--json")
	got := oneJSON(t, out)
	if got["feature_review"] != "changed" || got["pause_code"] != "source_mutated" {
		t.Fatalf("status %v", got)
	}
}

// An unanswered delivered feature prompt reports feature_review as "open", and
// one whose delivery is unknown reports "unsent".
func TestStatusDistinguishesDeliveredAndUnsentFeaturePrompts(t *testing.T) {
	e := newCLI(t)
	seedFeature(t, e, true)
	setPromptState := func(state string) {
		db := rawDB(t, &durable{root: e.root, home: e.home})
		defer db.Close()
		if _, err := db.Exec(`UPDATE effects SET state=? WHERE kind='feature_review_prompt'`, state); err != nil {
			t.Fatal(err)
		}
	}
	setPromptState("acknowledged")
	_, out, _ := e.sub("status", "--json")
	if got := oneJSON(t, out); got["feature_review"] != "open" || got["pause_code"] != "review_unknown" {
		t.Fatalf("delivered status %v", got)
	}
	setPromptState("delivery_unknown")
	_, out, _ = e.sub("status", "--json")
	if got := oneJSON(t, out); got["feature_review"] != "unsent" || got["pause_code"] != "review_unknown" {
		t.Fatalf("unsent status %v", got)
	}
}
