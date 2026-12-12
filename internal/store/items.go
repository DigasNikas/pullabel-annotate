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
	HeadSHA   string // empty when unknown: added before revisions were kept
	BaseSHA   string
	SampledBy string
}

// ExportRow is one rater's answer for one MR: a label, or a skip.
type ExportRow struct {
	ProjectID int64
	MRIID     int64
	MergeSHA  string
	HeadSHA   string
	BaseSHA   string
	SampledBy string
	RaterID   int64
	Key       string    // empty for a skip
	LabeledAt time.Time // zero for a skip
	Skipped   bool
	SkippedAt *time.Time // nil for a label, and for skips recorded before skip times were kept
}

type Progress struct {
	Items  int `json:"items"`
	Mine   int `json:"mine"`
	Raters int `json:"raters"` // people who've labeled at least one MR
}

// AddItems inserts items that aren't in the dataset yet and counts the rest as skipped.
// Each event in evs is recorded with the counts filled in as "added" and
// "already_in_dataset".
func (s *Store) AddItems(ctx context.Context, datasetID string, items []Item, evs ...Event) (added, skipped int, err error) {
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
		res, err := tx.ExecContext(ctx, s.q(`INSERT INTO items (dataset_id, project_id, mr_iid, merge_sha, head_sha, base_sha, sampled_by, added_at, seq)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (dataset_id, project_id, mr_iid) DO NOTHING`), datasetID, it.ProjectID, it.MRIID, it.MergeSHA, nullable(it.HeadSHA), nullable(it.BaseSHA), it.SampledBy, now, seq+1)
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
	for i := range evs {
		d := map[string]any{}
		for k, v := range evs[i].Detail {
			d[k] = v
		}
		d["added"], d["already_in_dataset"] = added, skipped
		evs[i].Detail = d
	}
	if err := s.recordEvents(ctx, tx, datasetID, evs); err != nil {
		return 0, 0, err
	}
	return added, skipped, tx.Commit()
}

// ItemKey names one MR in a dataset.
type ItemKey struct {
	ProjectID int64 `json:"project_id"`
	MRIID     int64 `json:"mr_iid"`
}

// ItemKeys lists the MRs in a dataset in the order they were added.
func (s *Store) ItemKeys(ctx context.Context, datasetID string) ([]ItemKey, error) {
	rows, err := s.db.QueryContext(ctx, s.q("SELECT project_id, mr_iid FROM items WHERE dataset_id = ? ORDER BY seq, project_id, mr_iid"), datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []ItemKey{}
	for rows.Next() {
		var k ItemKey
		if err := rows.Scan(&k.ProjectID, &k.MRIID); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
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
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT i.project_id, i.mr_iid, i.merge_sha, COALESCE(i.head_sha, ''), COALESCE(i.base_sha, ''), i.sampled_by
		FROM items i
		WHERE i.dataset_id = ?
		  AND NOT EXISTS (SELECT 1 FROM labels l WHERE l.dataset_id = i.dataset_id AND l.project_id = i.project_id AND l.mr_iid = i.mr_iid AND l.rater_id = ?)
		  AND NOT EXISTS (SELECT 1 FROM skips k WHERE k.dataset_id = i.dataset_id AND k.project_id = i.project_id AND k.mr_iid = i.mr_iid AND k.rater_id = ?)
		ORDER BY `+labelCount+`, (i.seq * ?) % `+orderPrime+`, i.seq, i.project_id, i.mr_iid
		LIMIT ?`), datasetID, raterID, raterID, mult, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it := Item{DatasetID: datasetID}
		if err := rows.Scan(&it.ProjectID, &it.MRIID, &it.MergeSHA, &it.HeadSHA, &it.BaseSHA, &it.SampledBy); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetLabel records or replaces a rater's label. Every rater labels every
// item once; there's no cap on how many raters label an item.
// ErrNotFound: no such item. ErrConflict: key unknown or retired.
func (s *Store) SetLabel(ctx context.Context, datasetID string, projectID, mrIID, raterID int64, key string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var n int
	if err := tx.QueryRowContext(ctx, s.q("SELECT COUNT(*) FROM items WHERE dataset_id = ? AND project_id = ? AND mr_iid = ?"),
		datasetID, projectID, mrIID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}

	var retired int
	err = tx.QueryRowContext(ctx, s.q("SELECT retired FROM label_keys WHERE dataset_id = ? AND key = ?"), datasetID, key).Scan(&retired)
	if errors.Is(err, sql.ErrNoRows) || retired == 1 {
		return ErrConflict
	}
	if err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO labels (dataset_id, project_id, mr_iid, rater_id, key, labeled_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (dataset_id, project_id, mr_iid, rater_id) DO UPDATE SET key = excluded.key, labeled_at = excluded.labeled_at`),
		datasetID, projectID, mrIID, raterID, key, formatTime(now)); err != nil {
		return err
	}
	// One answer per rater and MR: a label replaces an earlier skip.
	if _, err := tx.ExecContext(ctx, s.q("DELETE FROM skips WHERE dataset_id = ? AND project_id = ? AND mr_iid = ? AND rater_id = ?"),
		datasetID, projectID, mrIID, raterID); err != nil {
		return err
	}
	return tx.Commit()
}

// Skip hides an item from one rater's queue and records when, and why if
// reason isn't empty (see SkipNoAccess). Skipping twice keeps the first time.
func (s *Store) Skip(ctx context.Context, datasetID string, projectID, mrIID, raterID int64, now time.Time, reason string) error {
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
	var why any
	if reason != "" {
		why = reason
	}
	if skips == 0 {
		if _, err := tx.ExecContext(ctx, s.q("INSERT INTO skips (dataset_id, project_id, mr_iid, rater_id, skipped_at, reason) VALUES (?, ?, ?, ?, ?, ?)"),
			datasetID, projectID, mrIID, raterID, formatTime(now), why); err != nil {
			return err
		}
	} else if why != nil {
		if _, err := tx.ExecContext(ctx, s.q("UPDATE skips SET reason = ? WHERE dataset_id = ? AND project_id = ? AND mr_iid = ? AND rater_id = ?"),
			why, datasetID, projectID, mrIID, raterID); err != nil {
			return err
		}
	}
	// One answer per rater and MR: a skip replaces an earlier label.
	if _, err := tx.ExecContext(ctx, s.q("DELETE FROM labels WHERE dataset_id = ? AND project_id = ? AND mr_iid = ? AND rater_id = ?"),
		datasetID, projectID, mrIID, raterID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Progress(ctx context.Context, datasetID string, raterID int64) (Progress, error) {
	var p Progress
	err := s.db.QueryRowContext(ctx, s.q(`SELECT
		(SELECT COUNT(*) FROM items WHERE dataset_id = ?),
		(SELECT COUNT(*) FROM labels WHERE dataset_id = ? AND rater_id = ?),
		(SELECT COUNT(DISTINCT rater_id) FROM labels WHERE dataset_id = ?)`),
		datasetID, datasetID, raterID, datasetID).Scan(&p.Items, &p.Mine, &p.Raters)
	return p, err
}

// ProgressAll is Progress for every dataset at once, keyed by dataset ID, in
// three queries. Datasets with no items are missing; their progress is zero.
func (s *Store) ProgressAll(ctx context.Context, raterID int64) (map[string]Progress, error) {
	out := map[string]Progress{}
	count := func(query string, set func(p *Progress, n int), args ...any) error {
		rows, err := s.db.QueryContext(ctx, s.q(query), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				id string
				n  int
			)
			if err := rows.Scan(&id, &n); err != nil {
				return err
			}
			p := out[id]
			set(&p, n)
			out[id] = p
		}
		return rows.Err()
	}
	if err := count("SELECT dataset_id, COUNT(*) FROM items GROUP BY dataset_id", func(p *Progress, n int) { p.Items = n }); err != nil {
		return nil, err
	}
	if err := count("SELECT dataset_id, COUNT(*) FROM labels WHERE rater_id = ? GROUP BY dataset_id", func(p *Progress, n int) { p.Mine = n }, raterID); err != nil {
		return nil, err
	}
	if err := count("SELECT dataset_id, COUNT(DISTINCT rater_id) FROM labels GROUP BY dataset_id", func(p *Progress, n int) { p.Raters = n }); err != nil {
		return nil, err
	}
	return out, nil
}

// ExportRows streams every label and every skip, ordered by project, MR and
// rater; a label comes before a skip by the same rater on the same MR.
func (s *Store) ExportRows(ctx context.Context, datasetID string, fn func(ExportRow) error) error {
	rows, err := s.db.QueryContext(ctx, s.q(`
		SELECT l.project_id, l.mr_iid, i.merge_sha, COALESCE(i.head_sha, ''), COALESCE(i.base_sha, ''), i.sampled_by, l.rater_id, l.key, l.labeled_at, 0 AS skipped
		FROM labels l JOIN items i ON i.dataset_id = l.dataset_id AND i.project_id = l.project_id AND i.mr_iid = l.mr_iid
		WHERE l.dataset_id = ?
		UNION ALL
		SELECT k.project_id, k.mr_iid, i.merge_sha, COALESCE(i.head_sha, ''), COALESCE(i.base_sha, ''), i.sampled_by, k.rater_id, '', k.skipped_at, 1 AS skipped
		FROM skips k JOIN items i ON i.dataset_id = k.dataset_id AND i.project_id = k.project_id AND i.mr_iid = k.mr_iid
		WHERE k.dataset_id = ?
		ORDER BY 1, 2, 7, 10`), datasetID, datasetID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			r       ExportRow
			at      sql.NullString
			skipped int
		)
		if err := rows.Scan(&r.ProjectID, &r.MRIID, &r.MergeSHA, &r.HeadSHA, &r.BaseSHA, &r.SampledBy, &r.RaterID, &r.Key, &at, &skipped); err != nil {
			return err
		}
		r.Skipped = skipped == 1
		if at.Valid {
			t, err := parseTime(at.String)
			if err != nil {
				return err
			}
			if r.Skipped {
				r.SkippedAt = &t
			} else {
				r.LabeledAt = t
			}
		}
		if err := fn(r); err != nil {
			return err
		}
	}
	return rows.Err()
}

// nullable stores an empty string as NULL.
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
