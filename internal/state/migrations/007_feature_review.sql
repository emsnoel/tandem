-- One review of the whole feature a run built, asked of the reviewer pane after
-- the last task is accepted. It is a run-level record, not a task, attempt or
-- job, so it adds nothing to jobs, review_results or waivers.
CREATE TABLE feature_reviews (
 id TEXT PRIMARY KEY, run_id TEXT NOT NULL REFERENCES runs(id),
 base_hash TEXT NOT NULL REFERENCES artifacts(hash),
 tree_hash TEXT NOT NULL REFERENCES artifacts(hash),
 patch_hash TEXT NOT NULL REFERENCES artifacts(hash),
 state TEXT NOT NULL CHECK(state IN ('open','passed','changes_requested','failed','waived','superseded')),
 result_hash TEXT REFERENCES artifacts(hash), reason_hash TEXT REFERENCES artifacts(hash),
 created_ms INTEGER NOT NULL, completed_ms INTEGER,
 -- asked_ms is when the reviewer was first seen finished after the prompt. refused_hash is the
 -- last refused reply the reviewer was told about. prompt_effect_id is the
 -- effect that asks for this review.
 asked_ms INTEGER, refused_hash TEXT, prompt_effect_id TEXT
) STRICT;
CREATE INDEX feature_reviews_run ON feature_reviews(run_id,created_ms);
