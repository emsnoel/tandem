package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/emsnoel/tandem/internal/workflow"
)

// Feature review states.
const (
	FeatureReviewOpen             = "open"
	FeatureReviewPassed           = "passed"
	FeatureReviewChangesRequested = "changes_requested"
	FeatureReviewFailed           = "failed"
	FeatureReviewWaived           = "waived"
	// FeatureReviewSuperseded is an open review given up because the tree
	// changed under it. A fresh review replaces it.
	FeatureReviewSuperseded = "superseded"
)

// FeatureReview is the one review of everything a run built, covering the tree
// at TreeHash against the checkout the run started from (BaseHash).
type FeatureReview struct {
	ID, RunID, BaseHash, TreeHash, PatchHash string
	State                                    string
	ResultHash, ReasonHash                   string
	CreatedMS                                int64
	CompletedMS                              int64
	// AskedMS is when the reviewer was first seen finished after the prompt, 0 before that.
	AskedMS int64
	// PromptEffectID is the effect that asks for this review, empty until stored.
	PromptEffectID string
}

const featureReviewColumns = `id,run_id,base_hash,tree_hash,patch_hash,state,result_hash,reason_hash,created_ms,completed_ms,asked_ms,prompt_effect_id`

func scanFeatureReview(row interface{ Scan(...any) error }) (FeatureReview, error) {
	var f FeatureReview
	var result, reason, prompt sql.NullString
	var completed, asked sql.NullInt64
	err := row.Scan(&f.ID, &f.RunID, &f.BaseHash, &f.TreeHash, &f.PatchHash, &f.State, &result, &reason, &f.CreatedMS, &completed, &asked, &prompt)
	f.ResultHash, f.ReasonHash, f.CompletedMS = result.String, reason.String, completed.Int64
	f.AskedMS, f.PromptEffectID = asked.Int64, prompt.String
	return f, err
}

// InsertFeatureReview records an open feature review. Repeating it with the
// same id changes nothing, so a crash between steps is safe to redo.
func (s *Store) InsertFeatureReview(ctx context.Context, f FeatureReview) error {
	if err := s.writable(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO feature_reviews(id,run_id,base_hash,tree_hash,patch_hash,state,created_ms)
		VALUES(?,?,?,?,?,'open',?)`, f.ID, f.RunID, f.BaseHash, f.TreeHash, f.PatchHash, s.now().UnixMilli())
	return err
}

// GetFeatureReview reads one feature review.
func (s *Store) GetFeatureReview(ctx context.Context, id string) (FeatureReview, bool, error) {
	f, err := scanFeatureReview(s.db.QueryRowContext(ctx, `SELECT `+featureReviewColumns+` FROM feature_reviews WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return FeatureReview{}, false, nil
	}
	return f, err == nil, err
}

// LatestFeatureReview is the run's most recent feature review.
func (s *Store) LatestFeatureReview(ctx context.Context, runID string) (FeatureReview, bool, error) {
	f, err := scanFeatureReview(s.db.QueryRowContext(ctx, `SELECT `+featureReviewColumns+` FROM feature_reviews
		WHERE run_id=? ORDER BY created_ms DESC, rowid DESC LIMIT 1`, runID))
	if errors.Is(err, sql.ErrNoRows) {
		return FeatureReview{}, false, nil
	}
	return f, err == nil, err
}

// FeatureReviews lists the run's feature reviews, oldest first.
func (s *Store) FeatureReviews(ctx context.Context, runID string) ([]FeatureReview, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+featureReviewColumns+` FROM feature_reviews WHERE run_id=? ORDER BY created_ms, rowid`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FeatureReview
	for rows.Next() {
		f, err := scanFeatureReview(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FeatureReviewDone says whether the run has a feature review that passed or
// was waived.
func (s *Store) FeatureReviewDone(ctx context.Context, runID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM feature_reviews WHERE run_id=? AND state IN ('passed','waived')`, runID).Scan(&n)
	return n > 0, err
}

// CompleteFeatureReview ends an open feature review as to. See SettleFeatureReview.
func (s *Store) CompleteFeatureReview(ctx context.Context, id, to, resultHash, reasonHash string) error {
	return s.SettleFeatureReview(ctx, FeatureSettle{ReviewID: id, To: to, ResultHash: resultHash, ReasonHash: reasonHash})
}

// FeatureSettle is everything that changes when a feature review ends.
type FeatureSettle struct {
	ReviewID, To           string
	ResultHash, ReasonHash string
	// PromptID, when set, is the review's prompt effect. PromptTo is how it
	// settles: "acknowledged" for a recorded reply, "cancelled" otherwise.
	PromptID, PromptTo string
	// RunState, when set, is the run's new state, with PauseCode, and is
	// written after the prompt is settled.
	RunState, PauseCode string
}

// SettleFeatureReview ends a feature review, settles its prompt and sets the
// run's state in one transaction, so a crash leaves none of them changed. The
// review ends as To with the stored reply (ResultHash) or the reason it was
// waived (ReasonHash). Only an open review completes, except that a review
// that asked for changes or failed can be waived. Any other state is a
// conflict and changes nothing.
func (s *Store) SettleFeatureReview(ctx context.Context, f FeatureSettle) error {
	if err := s.writable(); err != nil {
		return err
	}
	switch f.To {
	case FeatureReviewPassed, FeatureReviewChangesRequested, FeatureReviewFailed, FeatureReviewWaived, FeatureReviewSuperseded:
	default:
		return invalid("a feature review completes as passed, changes_requested, failed, waived or superseded, not %q", f.To)
	}
	if f.PromptID != "" && f.PromptTo != "acknowledged" && f.PromptTo != "cancelled" {
		return invalid("a review prompt is resolved as acknowledged or cancelled")
	}
	if f.RunState != "" {
		switch f.RunState {
		case "running", "paused", "stopping", "finished":
		default:
			return fmt.Errorf("%w: a settle does not set %q", workflow.ErrInvalidTransition, f.RunState)
		}
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.rollback()
	now := s.now().UnixMilli()
	res, err := tx.conn.ExecContext(ctx, `UPDATE feature_reviews SET state=?, result_hash=COALESCE(?,result_hash), reason_hash=?, completed_ms=? WHERE id=? AND (state='open' OR (state IN ('changes_requested','failed') AND ?='waived'))`,
		f.To, nullable(f.ResultHash), nullable(f.ReasonHash), now, f.ReviewID, f.To)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("%w: feature review %s is not open", workflow.ErrConflict, f.ReviewID)
	}
	var runID string
	if err := tx.conn.QueryRowContext(ctx, `SELECT run_id FROM feature_reviews WHERE id=?`, f.ReviewID).Scan(&runID); err != nil {
		return err
	}
	// A run already paused with this code keeps its pause row as it is, so the
	// settle does not raise pause_generation or version, or clear pause_effect_id.
	keepPause := false
	if f.RunState == "paused" {
		var st string
		var code sql.NullString
		if err := tx.conn.QueryRowContext(ctx, `SELECT state,pause_code FROM runs WHERE id=?`, runID).Scan(&st, &code); err != nil {
			return err
		}
		keepPause = st == "paused" && code.String == f.PauseCode
	}
	if f.PromptID != "" {
		if _, err := resolveReviewPrompt(ctx, tx, now, runID, "", f.PromptID, f.PromptTo, keepPause); err != nil {
			return err
		}
	}
	if f.RunState != "" && !keepPause {
		if err := execRunState(ctx, tx.conn, runID, f.RunState, f.PauseCode, "", ""); err != nil {
			return err
		}
	}
	return tx.commit(ctx)
}

// MarkFeatureReviewAsked records when the review's reviewer was first seen
// finished after the prompt. Only the first call counts.
func (s *Store) MarkFeatureReviewAsked(ctx context.Context, id string) error {
	if err := s.writable(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE feature_reviews SET asked_ms=? WHERE id=? AND asked_ms IS NULL`, s.now().UnixMilli(), id)
	return err
}

// RestartFeatureReviewWindow forgets when the review was asked, so the next
// settled pass starts a fresh window. It keeps the refused replies already told.
func (s *Store) RestartFeatureReviewWindow(ctx context.Context, id string) error {
	if err := s.writable(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE feature_reviews SET asked_ms=NULL WHERE id=?`, id)
	return err
}

// ClearFeatureReviewAsked forgets when the review was asked and every refused
// reply it was told about, for a prompt that is typed again.
func (s *Store) ClearFeatureReviewAsked(ctx context.Context, id string) error {
	if err := s.writable(); err != nil {
		return err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.rollback()
	if _, err := tx.conn.ExecContext(ctx, `UPDATE feature_reviews SET asked_ms=NULL WHERE id=?`, id); err != nil {
		return err
	}
	if _, err := tx.conn.ExecContext(ctx, `DELETE FROM feature_review_refusals WHERE review_id=?`, id); err != nil {
		return err
	}
	return tx.commit(ctx)
}

// ClaimFeatureReviewRefusal claims the right to tell the reviewer why the reply
// with this hash was refused. It is true once per distinct reply while the
// review is open, so a repeated pass does not tell the reviewer again.
func (s *Store) ClaimFeatureReviewRefusal(ctx context.Context, id, replyHash string) (bool, error) {
	if err := s.writable(); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO feature_review_refusals(review_id,reply_hash)
		SELECT id, ? FROM feature_reviews WHERE id=? AND state='open' ON CONFLICT DO NOTHING`, replyHash, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ReleaseFeatureReviewRefusal gives back a claim after the transport proved it
// sent nothing, so the next pass tells the reviewer.
func (s *Store) ReleaseFeatureReviewRefusal(ctx context.Context, id, replyHash string) error {
	if err := s.writable(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM feature_review_refusals WHERE review_id=? AND reply_hash=?`, id, replyHash)
	return err
}

// SetFeatureReviewPrompt records the effect that asks for the review. Setting
// the same id again changes nothing. A different id is a conflict.
func (s *Store) SetFeatureReviewPrompt(ctx context.Context, reviewID, effectID string) error {
	if err := s.writable(); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE feature_reviews SET prompt_effect_id=? WHERE id=? AND COALESCE(prompt_effect_id,'') IN ('',?)`, effectID, reviewID, effectID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: feature review %s already has a different prompt", workflow.ErrConflict, reviewID)
	}
	return nil
}
