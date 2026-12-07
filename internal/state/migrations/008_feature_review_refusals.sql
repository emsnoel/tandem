-- Every refused reply the feature reviewer has been told about, retained while
-- the review is open, and cleared if its prompt is typed again. Keeping the set
-- of hashes stops alternating log and pane reads from repeating a turn.
CREATE TABLE feature_review_refusals (
 review_id TEXT NOT NULL REFERENCES feature_reviews(id),
 reply_hash TEXT NOT NULL,
 PRIMARY KEY(review_id, reply_hash)
) STRICT;
ALTER TABLE feature_reviews DROP COLUMN refused_hash;
