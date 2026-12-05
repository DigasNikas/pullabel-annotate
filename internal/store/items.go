package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Item is a reference to one merged MR in a dataset. It carries no MR content.
type Item struct {
	DatasetID string
	ProjectID int64
	MRIID     int64
	MergeSHA  string
	SampledBy string
}

type ExportRow struct {
	ProjectID int64
	MRIID     int64
	MergeSHA  string
	SampledBy string
	RaterID   int64
	Key       string
	LabeledAt time.Time
}

type Progress struct {
	Items    int `json:"items"`
	Complete int `json:"complete"`
	Mine     int `json:"mine"`
}

// AddItems inserts items that aren't in the dataset yet and counts the rest as skipped.
func (s *Store) AddItems(ctx context.Context, datasetID string, items []Item) (added, skipped int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRowContext(ctx, s.q("SELECT COALESCE(MAX(seq), 0) FROM items WHERE dataset_id = ?"), datasetID).Scan(&seq); err != nil {
		return 0, 0, err
	}
	now := formatTime(time.Now())
	for _, it := range items {
		// ON CONFLICT lets two owners add overlapping MRs at the same time.
		// Concurrent batches may share seq values; order ties break on the key.
		res, err := tx.ExecContext(ctx, s.q(`INSERT INTO items (dataset_id, project_id, mr_iid, merge_sha, sampled_by, added_at, seq)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (dataset_id, project_id, mr_iid) DO NOTHING`), datasetID, it.ProjectID, it.MRIID, it.MergeSHA, it.SampledBy, now, seq+1)
		if err != nil {
			return 0, 0, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			skipped++
			continue
		}
		seq++
		added++
	}
	return added, skipped, tx.Commit()
}

// Multiplying seq by a rater-specific constant modulo a prime permutes the
// items per rater, with no randomness and no extra storage.
const orderPrime = "1000003"

func raterOrderMultiplier(raterID int64) int64 {
	if raterID < 0 {
		raterID = -raterID
	}
	return (raterID%999983)*104729%999983 + 1
}

const labelCount = `(SELECT COUNT(*) FROM labels l WHERE l.dataset_id = i.dataset_id AND l.project_id = i.project_id AND l.mr_iid = i.mr_iid)`

// Queue returns items the rater hasn't labeled or skipped and that still need
// labels, fewest labels first. Within the same label count each rater gets a
// different stable order, so raters working at once don't race for the same items.
func (s *Store) Queue(ctx context.Context, datasetID string, raterID int64, limit int) ([]Item, error) {
	mult := raterOrderMultiplier(raterID)
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT i.project_id, i.mr_iid, i.merge_sha, i.sampled_by
		FROM items i JOIN datasets d ON d.id = i.dataset_id
		WHERE i.dataset_id = ?
		  AND NOT EXISTS (SELECT 1 FROM labels l WHERE l.dataset_id = i.dataset_id AND l.project_id = i.project_id AND l.mr_iid = i.mr_iid AND l.rater_id = ?)
		  AND NOT EXISTS (SELECT 1 FROM skips k WHERE k.dataset_id = i.dataset_id AND k.project_id = i.project_id AND k.mr_iid = i.mr_iid AND k.rater_id = ?)
		  AND `+labelCount+` < d.raters_per_mr
		ORDER BY `+labelCount+`, (i.seq * ?) % `+orderPrime+`, i.seq, i.project_id, i.mr_iid
		LIMIT ?`), datasetID, raterID, raterID, mult, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it := Item{DatasetID: datasetID}
		if err := rows.Scan(&it.ProjectID, &it.MRIID, &it.MergeSHA, &it.SampledBy); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetLabel records or replaces a rater's label. ErrNotFound: no such item.
// ErrConflict: key unknown or retired, or the item already has enough labels.
func (s *Store) SetLabel(ctx context.Context, datasetID string, projectID, mrIID, raterID int64, key string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	target, err := s.lockItem(ctx, tx, datasetID, projectID, mrIID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	var retired int
	err = tx.QueryRowContext(ctx, s.q("SELECT retired FROM label_keys WHERE dataset_id = ? AND key = ?"), datasetID, key).Scan(&retired)
	if errors.Is(err, sql.ErrNoRows) || retired == 1 {
		return ErrConflict
	}
	if err != nil {
		return err
	}

	var mine, total int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT COALESCE(SUM(CASE WHEN rater_id = ? THEN 1 ELSE 0 END), 0), COUNT(*)
		FROM labels WHERE dataset_id = ? AND project_id = ? AND mr_iid = ?`), raterID, datasetID, projectID, mrIID).Scan(&mine, &total); err != nil {
		return err
	}
	if mine > 0 {
		_, err = tx.ExecContext(ctx, s.q("UPDATE labels SET key = ?, labeled_at = ? WHERE dataset_id = ? AND project_id = ? AND mr_iid = ? AND rater_id = ?"),
			key, formatTime(now), datasetID, projectID, mrIID, raterID)
	} else {
		if total >= target {
			return ErrConflict
		}
		_, err = tx.ExecContext(ctx, s.q("INSERT INTO labels (dataset_id, project_id, mr_iid, rater_id, key, labeled_at) VALUES (?, ?, ?, ?, ?, ?)"),
			datasetID, projectID, mrIID, raterID, key, formatTime(now))
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// lockItem locks one item row for the rest of tx (Postgres) and returns its
// dataset's raters_per_mr target.
func (s *Store) lockItem(ctx context.Context, tx *sql.Tx, datasetID string, projectID, mrIID int64) (int, error) {
	var target int
	err := tx.QueryRowContext(ctx, s.q(`SELECT d.raters_per_mr FROM items i JOIN datasets d ON d.id = i.dataset_id
		WHERE i.dataset_id = ? AND i.project_id = ? AND i.mr_iid = ?`+s.lockSuffix()), datasetID, projectID, mrIID).Scan(&target)
	return target, err
}

// Skip hides an item from one rater's queue. Skipping twice is fine.
func (s *Store) Skip(ctx context.Context, datasetID string, projectID, mrIID, raterID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var items, skips int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT
		(SELECT COUNT(*) FROM items WHERE dataset_id = ? AND project_id = ? AND mr_iid = ?),
		(SELECT COUNT(*) FROM skips WHERE dataset_id = ? AND project_id = ? AND mr_iid = ? AND rater_id = ?)`),
		datasetID, projectID, mrIID, datasetID, projectID, mrIID, raterID).Scan(&items, &skips); err != nil {
		return err
	}
	if items == 0 {
		return ErrNotFound
	}
	if skips == 0 {
		if _, err := tx.ExecContext(ctx, s.q("INSERT INTO skips (dataset_id, project_id, mr_iid, rater_id) VALUES (?, ?, ?, ?)"),
			datasetID, projectID, mrIID, raterID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Progress(ctx context.Context, datasetID string, raterID int64) (Progress, error) {
	var p Progress
	err := s.db.QueryRowContext(ctx, s.q(`SELECT
		(SELECT COUNT(*) FROM items WHERE dataset_id = ?),
		(SELECT COUNT(*) FROM items i JOIN datasets d ON d.id = i.dataset_id WHERE i.dataset_id = ? AND `+labelCount+` >= d.raters_per_mr),
		(SELECT COUNT(*) FROM labels WHERE dataset_id = ? AND rater_id = ?)`),
		datasetID, datasetID, datasetID, raterID).Scan(&p.Items, &p.Complete, &p.Mine)
	return p, err
}

// ExportRows streams every label, ordered by project, MR and rater.
func (s *Store) ExportRows(ctx context.Context, datasetID string, fn func(ExportRow) error) error {
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT l.project_id, l.mr_iid, i.merge_sha, i.sampled_by, l.rater_id, l.key, l.labeled_at
		FROM labels l JOIN items i ON i.dataset_id = l.dataset_id AND i.project_id = l.project_id AND i.mr_iid = l.mr_iid
		WHERE l.dataset_id = ?
		ORDER BY l.project_id, l.mr_iid, l.rater_id`), datasetID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r ExportRow
		var at string
		if err := rows.Scan(&r.ProjectID, &r.MRIID, &r.MergeSHA, &r.SampledBy, &r.RaterID, &r.Key, &at); err != nil {
			return err
		}
		if r.LabeledAt, err = parseTime(at); err != nil {
			return err
		}
		if err := fn(r); err != nil {
			return err
		}
	}
	return rows.Err()
}
