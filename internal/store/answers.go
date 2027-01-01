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
	At        time.Time
}

// DeleteLabel takes back a rater's label; the MR returns to their queue.
func (f *ForgeStore) DeleteLabel(ctx context.Context, datasetID string, projectID, mrIID, raterID int64) error {
	return f.deleteAnswer(ctx, datasetID, projectID, mrIID, raterID, "key IS NOT NULL")
}

// DeleteSkip takes back a rater's skip; the MR returns to their queue.
func (f *ForgeStore) DeleteSkip(ctx context.Context, datasetID string, projectID, mrIID, raterID int64) error {
	return f.deleteAnswer(ctx, datasetID, projectID, mrIID, raterID, "key IS NULL")
}

// deleteAnswer deletes a rater's answer if it's of the kind named. Taking back
// one that isn't there is fine.
func (f *ForgeStore) deleteAnswer(ctx context.Context, datasetID string, projectID, mrIID, raterID int64, kind string) error {
	return f.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, f.q("DELETE FROM answers WHERE forge_id = ? AND dataset_id = ? AND project_id = ? AND mr_iid = ? AND rater_id = ? AND "+kind),
			f.id, datasetID, projectID, mrIID, raterID)
		return err
	})
}

// Answers lists one rater's labels and skips in a dataset, newest first.
func (f *ForgeStore) Answers(ctx context.Context, datasetID string, raterID int64) ([]Answer, error) {
	out := []Answer{}
	err := f.read(ctx, func(db querier) error {
		rows, err := db.QueryContext(ctx, f.q(`SELECT i.project_id, i.mr_iid, i.merge_sha, a.key, a.answered_at
			FROM items i JOIN answers a ON `+answersToItem+`
			WHERE i.forge_id = ? AND i.dataset_id = ? AND a.rater_id = ?
			ORDER BY a.answered_at DESC, i.project_id, i.mr_iid`), f.id, datasetID, raterID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				a   Answer
				key sql.NullString
				at  string
			)
			if err := rows.Scan(&a.ProjectID, &a.MRIID, &a.MergeSHA, &key, &at); err != nil {
				return err
			}
			a.Key, a.Skipped = key.String, !key.Valid
			if a.At, err = parseTime(at); err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	return out, err
}
