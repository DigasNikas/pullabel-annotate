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
	HeadSHA   string
	BaseSHA   string // empty when the forge's search doesn't say
	SampledBy string
}

// ExportRow is one rater's answer for one MR: a label, or a skip.
type ExportRow struct {
	ProjectID int64
	MRIID     int64
	MergeSHA  string
	HeadSHA   string
	BaseSHA   string // empty when the forge's search doesn't say
	SampledBy string
	RaterID   int64
	Key       string // empty for a skip
	Skipped   bool
	At        time.Time
}

// Progress is how far a dataset is, for one rater.
type Progress struct {
	Items  int `json:"items"`
	Mine   int `json:"mine"`   // MRs they've labeled
	Raters int `json:"raters"` // people who've labeled at least one MR
	Left   int `json:"left"`   // MRs they've neither labeled nor skipped
}

// AddItems inserts items that aren't in the dataset yet and counts the rest as skipped.
// Each event in evs is recorded with the counts filled in as "added" and
// "already_in_dataset".
func (f *ForgeStore) AddItems(ctx context.Context, datasetID string, items []Item, evs ...Event) (added, skipped int, err error) {
	err = f.change(ctx, datasetID, func(tx *sql.Tx) error {
		var seq int64
		if err := tx.QueryRowContext(ctx, f.q("SELECT COALESCE(MAX(seq), 0) FROM items WHERE forge_id = ? AND dataset_id = ?"), f.id, datasetID).Scan(&seq); err != nil {
			return err
		}
		now := formatTime(time.Now())
		for _, it := range items {
			// ON CONFLICT lets two owners add overlapping MRs at the same time.
			// Concurrent batches may share seq values; order ties break on the key.
			res, err := tx.ExecContext(ctx, f.q(`INSERT INTO items (forge_id, dataset_id, project_id, mr_iid, merge_sha, head_sha, base_sha, sampled_by, added_at, seq)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (forge_id, dataset_id, project_id, mr_iid) DO NOTHING`),
				f.id, datasetID, it.ProjectID, it.MRIID, it.MergeSHA, it.HeadSHA, nullable(it.BaseSHA), it.SampledBy, now, seq+1)
			if err != nil {
				return err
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
		return f.recordEvents(ctx, tx, datasetID, evs)
	})
	if err != nil {
		return 0, 0, err
	}
	return added, skipped, nil
}

// ItemKey names one MR in a dataset.
type ItemKey struct {
	ProjectID int64 `json:"project_id"`
	MRIID     int64 `json:"mr_iid"`
}

// ItemKeys lists the MRs in a dataset in the order they were added.
func (f *ForgeStore) ItemKeys(ctx context.Context, datasetID string) ([]ItemKey, error) {
	keys := []ItemKey{}
	err := f.read(ctx, func(db querier) error {
		rows, err := db.QueryContext(ctx, f.q("SELECT project_id, mr_iid FROM items WHERE forge_id = ? AND dataset_id = ? ORDER BY seq, project_id, mr_iid"), f.id, datasetID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k ItemKey
			if err := rows.Scan(&k.ProjectID, &k.MRIID); err != nil {
				return err
			}
			keys = append(keys, k)
		}
		return rows.Err()
	})
	return keys, err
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

// answersToItem matches an item i with its answers a.
const answersToItem = "a.forge_id = i.forge_id AND a.dataset_id = i.dataset_id AND a.project_id = i.project_id AND a.mr_iid = i.mr_iid"

// Queue returns items the rater hasn't labeled or skipped and that still need
// labels, fewest labels first. Within the same label count each rater gets a
// different stable order, so raters working at once don't race for the same items.
func (f *ForgeStore) Queue(ctx context.Context, datasetID string, raterID int64, limit int) ([]Item, error) {
	var out []Item
	err := f.read(ctx, func(db querier) error {
		// COUNT(a.key) leaves out skips, whose key is NULL.
		rows, err := db.QueryContext(ctx, f.q(`SELECT i.project_id, i.mr_iid, i.merge_sha, i.head_sha, COALESCE(i.base_sha, ''), i.sampled_by
			FROM items i
			WHERE i.forge_id = ? AND i.dataset_id = ?
			  AND NOT EXISTS (SELECT 1 FROM answers a WHERE `+answersToItem+` AND a.rater_id = ?)
			ORDER BY (SELECT COUNT(a.key) FROM answers a WHERE `+answersToItem+`), (i.seq * ?) % `+orderPrime+`, i.seq, i.project_id, i.mr_iid
			LIMIT ?`), f.id, datasetID, raterID, raterOrderMultiplier(raterID), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			it := Item{DatasetID: datasetID}
			if err := rows.Scan(&it.ProjectID, &it.MRIID, &it.MergeSHA, &it.HeadSHA, &it.BaseSHA, &it.SampledBy); err != nil {
				return err
			}
			out = append(out, it)
		}
		return rows.Err()
	})
	return out, err
}

// SetLabel records or replaces a rater's label. Every rater labels every
// item once; there's no cap on how many raters label an item.
// ErrNotFound: no such item. ErrConflict: key unknown or retired.
func (f *ForgeStore) SetLabel(ctx context.Context, datasetID string, projectID, mrIID, raterID int64, key string, now time.Time) error {
	return f.change(ctx, datasetID, func(tx *sql.Tx) error {
		if err := f.itemExists(ctx, tx, datasetID, projectID, mrIID); err != nil {
			return err
		}
		var retired int
		err := tx.QueryRowContext(ctx, f.q("SELECT retired FROM label_keys WHERE forge_id = ? AND dataset_id = ? AND key = ?"+f.s.keepRow()), f.id, datasetID, key).Scan(&retired)
		if errors.Is(err, sql.ErrNoRows) || retired == 1 {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, f.q(`INSERT INTO answers (forge_id, dataset_id, project_id, mr_iid, rater_id, key, answered_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (forge_id, dataset_id, project_id, mr_iid, rater_id)
			DO UPDATE SET key = excluded.key, skip_reason = NULL, answered_at = excluded.answered_at`),
			f.id, datasetID, projectID, mrIID, raterID, key, formatTime(now))
		return err
	})
}

// Skip hides an item from one rater's queue and records when, and why if
// reason isn't empty (see SkipNoAccess). Skipping twice keeps the first time.
func (f *ForgeStore) Skip(ctx context.Context, datasetID string, projectID, mrIID, raterID int64, now time.Time, reason string) error {
	return f.change(ctx, datasetID, func(tx *sql.Tx) error {
		if err := f.itemExists(ctx, tx, datasetID, projectID, mrIID); err != nil {
			return err
		}
		// On the right of each =, answers is the row as it was: a label's key
		// isn't NULL, and it has no reason.
		_, err := tx.ExecContext(ctx, f.q(`INSERT INTO answers (forge_id, dataset_id, project_id, mr_iid, rater_id, skip_reason, answered_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (forge_id, dataset_id, project_id, mr_iid, rater_id) DO UPDATE SET
				key = NULL,
				skip_reason = COALESCE(excluded.skip_reason, answers.skip_reason),
				answered_at = CASE WHEN answers.key IS NULL THEN answers.answered_at ELSE excluded.answered_at END`),
			f.id, datasetID, projectID, mrIID, raterID, nullable(reason), formatTime(now))
		return err
	})
}

// itemExists returns ErrNotFound when the dataset has no such MR. One that's
// there stays as long as the dataset does.
func (f *ForgeStore) itemExists(ctx context.Context, tx *sql.Tx, datasetID string, projectID, mrIID int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, f.q("SELECT COUNT(*) FROM items WHERE forge_id = ? AND dataset_id = ? AND project_id = ? AND mr_iid = ?"),
		f.id, datasetID, projectID, mrIID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (f *ForgeStore) Progress(ctx context.Context, datasetID string, raterID int64) (Progress, error) {
	var p Progress
	err := f.read(ctx, func(db querier) error {
		return db.QueryRowContext(ctx, f.q(`SELECT i.n, a.mine, a.raters, i.n - a.done FROM
			(SELECT COUNT(*) AS n FROM items WHERE forge_id = ? AND dataset_id = ?) i,
			(SELECT `+progressColumns+` FROM answers WHERE forge_id = ? AND dataset_id = ?) a`),
			f.id, datasetID, raterID, raterID, f.id, datasetID).Scan(&p.Items, &p.Mine, &p.Raters, &p.Left)
	})
	return p, err
}

// progressColumns count answers for Progress. Both placeholders are the rater.
const progressColumns = `COUNT(CASE WHEN rater_id = ? THEN key END) AS mine,
	COUNT(CASE WHEN rater_id = ? THEN 1 END) AS done,
	COUNT(DISTINCT CASE WHEN key IS NOT NULL THEN rater_id END) AS raters`

// ProgressAll is Progress for every dataset at once, keyed by dataset ID.
// Datasets with no items are missing; their progress is zero.
func (f *ForgeStore) ProgressAll(ctx context.Context, raterID int64) (map[string]Progress, error) {
	out := map[string]Progress{}
	err := f.read(ctx, func(db querier) error {
		rows, err := db.QueryContext(ctx, f.q(`SELECT i.dataset_id, i.n, COALESCE(a.mine, 0), COALESCE(a.raters, 0), i.n - COALESCE(a.done, 0) FROM
			(SELECT dataset_id, COUNT(*) AS n FROM items WHERE forge_id = ? GROUP BY dataset_id) i LEFT JOIN
			(SELECT dataset_id, `+progressColumns+` FROM answers WHERE forge_id = ? GROUP BY dataset_id) a
			ON a.dataset_id = i.dataset_id`), f.id, raterID, raterID, f.id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				id string
				p  Progress
			)
			if err := rows.Scan(&id, &p.Items, &p.Mine, &p.Raters, &p.Left); err != nil {
				return err
			}
			out[id] = p
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ExportRows streams every answer, ordered by project, MR and rater.
func (f *ForgeStore) ExportRows(ctx context.Context, datasetID string, fn func(ExportRow) error) error {
	return f.read(ctx, func(db querier) error {
		rows, err := db.QueryContext(ctx, f.q(`SELECT i.project_id, i.mr_iid, i.merge_sha, i.head_sha, COALESCE(i.base_sha, ''), i.sampled_by, a.rater_id, a.key, a.answered_at
			FROM items i JOIN answers a ON `+answersToItem+`
			WHERE i.forge_id = ? AND i.dataset_id = ?
			ORDER BY i.project_id, i.mr_iid, a.rater_id`), f.id, datasetID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				r   ExportRow
				key sql.NullString
				at  string
			)
			if err := rows.Scan(&r.ProjectID, &r.MRIID, &r.MergeSHA, &r.HeadSHA, &r.BaseSHA, &r.SampledBy, &r.RaterID, &key, &at); err != nil {
				return err
			}
			r.Key, r.Skipped = key.String, !key.Valid
			if r.At, err = parseTime(at); err != nil {
				return err
			}
			if err := fn(r); err != nil {
				return err
			}
		}
		return rows.Err()
	})
}

// nullable stores an empty string as NULL.
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
