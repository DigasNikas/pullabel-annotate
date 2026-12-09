package store

import (
	"context"
	"database/sql"
	"time"
)

// A rater has at most one answer per MR: a label or a skip. These let them
// take it back or see it again; nobody sees anyone else's.

// Answer is one of a rater's own answers.
type Answer struct {
	ProjectID int64
	MRIID     int64
	MergeSHA  string
	Key       string // empty for a skip
	Skipped   bool
	At        *time.Time // nil for skips recorded before skip times were kept
}

// DeleteLabel takes back a rater's label; the MR returns to their queue.
func (s *Store) DeleteLabel(ctx context.Context, datasetID string, projectID, mrIID, raterID int64) error {
	_, err := s.db.ExecContext(ctx, s.q("DELETE FROM labels WHERE dataset_id = ? AND project_id = ? AND mr_iid = ? AND rater_id = ?"),
		datasetID, projectID, mrIID, raterID)
	return err
}

// DeleteSkip takes back a rater's skip; the MR returns to their queue.
func (s *Store) DeleteSkip(ctx context.Context, datasetID string, projectID, mrIID, raterID int64) error {
	_, err := s.db.ExecContext(ctx, s.q("DELETE FROM skips WHERE dataset_id = ? AND project_id = ? AND mr_iid = ? AND rater_id = ?"),
		datasetID, projectID, mrIID, raterID)
	return err
}

// Answers lists one rater's labels and skips in a dataset, newest first.
func (s *Store) Answers(ctx context.Context, datasetID string, raterID int64) ([]Answer, error) {
	rows, err := s.db.QueryContext(ctx, s.q(`
		SELECT l.project_id, l.mr_iid, i.merge_sha, l.key, 0 AS skipped, l.labeled_at AS at
		FROM labels l JOIN items i ON i.dataset_id = l.dataset_id AND i.project_id = l.project_id AND i.mr_iid = l.mr_iid
		WHERE l.dataset_id = ? AND l.rater_id = ?
		UNION ALL
		SELECT k.project_id, k.mr_iid, i.merge_sha, '', 1, k.skipped_at
		FROM skips k JOIN items i ON i.dataset_id = k.dataset_id AND i.project_id = k.project_id AND i.mr_iid = k.mr_iid
		WHERE k.dataset_id = ? AND k.rater_id = ?
		ORDER BY 6 DESC, 1, 2`), datasetID, raterID, datasetID, raterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Answer{}
	for rows.Next() {
		var (
			a       Answer
			skipped int
			at      sql.NullString
		)
		if err := rows.Scan(&a.ProjectID, &a.MRIID, &a.MergeSHA, &a.Key, &skipped, &at); err != nil {
			return nil, err
		}
		a.Skipped = skipped == 1
		if at.Valid {
			t, err := parseTime(at.String)
			if err != nil {
				return nil, err
			}
			a.At = &t
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
