package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type Dataset struct {
	ID               string
	Name             string
	OwnerID          int64
	SourceProjectIDs []int64
	Keys             []Key
	Members          []Member
	// HiddenParts are the parts of an MR raters don't see while labeling
	// (title, description, changes, …). Never nil once read.
	HiddenParts []string
	CreatedAt   time.Time
}

type Key struct {
	Key     string `json:"key"`
	Retired bool   `json:"retired"`
}

type Member struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

// CreateDataset stores d with a new ID and creation time and returns it.
func (f *ForgeStore) CreateDataset(ctx context.Context, d Dataset, evs ...Event) (Dataset, error) {
	d.ID = newID()
	d.CreatedAt = time.Now().UTC()
	for i := range d.Keys {
		d.Keys[i].Retired = false
	}
	sources, err := json.Marshal(nonNil(d.SourceProjectIDs))
	if err != nil {
		return Dataset{}, err
	}
	d.HiddenParts = nonNilStrings(d.HiddenParts)
	hidden, err := json.Marshal(d.HiddenParts)
	if err != nil {
		return Dataset{}, err
	}
	err = f.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, f.q(`INSERT INTO datasets
			(forge_id, id, name, owner_id, source_project_ids, hidden_parts, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`),
			f.id, d.ID, d.Name, d.OwnerID, string(sources), string(hidden), formatTime(d.CreatedAt))
		if err != nil {
			return err
		}
		for i, k := range d.Keys {
			if _, err := tx.ExecContext(ctx, f.q("INSERT INTO label_keys (forge_id, dataset_id, key, retired, position) VALUES (?, ?, ?, 0, ?)"), f.id, d.ID, k.Key, i); err != nil {
				return err
			}
		}
		if err := f.insertMembers(ctx, tx, d.ID, d.Members); err != nil {
			return err
		}
		return f.recordEvents(ctx, tx, d.ID, evs)
	})
	if err != nil {
		return Dataset{}, err
	}
	return d, nil
}

func (f *ForgeStore) insertMembers(ctx context.Context, tx *sql.Tx, id string, members []Member) error {
	for _, m := range members {
		if _, err := tx.ExecContext(ctx, f.q("INSERT INTO dataset_members (forge_id, dataset_id, kind, ref) VALUES (?, ?, ?, ?)"), f.id, id, m.Kind, m.Ref); err != nil {
			return err
		}
	}
	return nil
}

func (f *ForgeStore) GetDataset(ctx context.Context, id string) (Dataset, error) {
	ds, err := f.queryDatasets(ctx, "WHERE forge_id = ? AND id = ?", f.id, id)
	if err != nil {
		return Dataset{}, err
	}
	if len(ds) == 0 {
		return Dataset{}, ErrNotFound
	}
	return ds[0], nil
}

func (f *ForgeStore) ListDatasets(ctx context.Context) ([]Dataset, error) {
	return f.queryDatasets(ctx, "WHERE forge_id = ?", f.id)
}

func (f *ForgeStore) queryDatasets(ctx context.Context, where string, args ...any) ([]Dataset, error) {
	var out []Dataset
	err := f.read(ctx, func(db querier) error {
		rows, err := db.QueryContext(ctx, f.q(`SELECT id, name, owner_id, source_project_ids, hidden_parts, created_at
			FROM datasets `+where+` ORDER BY created_at, id`), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				d                    Dataset
				sources, hidden, cAt string
			)
			if err := rows.Scan(&d.ID, &d.Name, &d.OwnerID, &sources, &hidden, &cAt); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(sources), &d.SourceProjectIDs); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(hidden), &d.HiddenParts); err != nil {
				return err
			}
			d.HiddenParts = nonNilStrings(d.HiddenParts)
			if d.CreatedAt, err = parseTime(cAt); err != nil {
				return err
			}
			out = append(out, d)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close() // before the next query: in memory, SQLite has one connection
		return f.loadKeysAndMembers(ctx, db, out, where, args...)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// loadKeysAndMembers fills in the keys and members of datasets, which were
// read with the same where clause: two queries, however many datasets.
func (f *ForgeStore) loadKeysAndMembers(ctx context.Context, db querier, datasets []Dataset, where string, args ...any) error {
	byID := make(map[string]*Dataset, len(datasets))
	for i := range datasets {
		datasets[i].Keys, datasets[i].Members = nil, nil
		byID[datasets[i].ID] = &datasets[i]
	}
	if len(datasets) == 0 {
		return nil
	}
	in := "forge_id = ? AND dataset_id IN (SELECT id FROM datasets " + where + ")"
	args = append([]any{f.id}, args...)
	rows, err := db.QueryContext(ctx, f.q("SELECT dataset_id, key, retired FROM label_keys WHERE "+in+" ORDER BY dataset_id, position"), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id      string
			k       Key
			retired int
		)
		if err := rows.Scan(&id, &k.Key, &retired); err != nil {
			return err
		}
		k.Retired = retired == 1
		if d := byID[id]; d != nil {
			d.Keys = append(d.Keys, k)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	members, err := db.QueryContext(ctx, f.q("SELECT dataset_id, kind, ref FROM dataset_members WHERE "+in+" ORDER BY dataset_id, kind, ref"), args...)
	if err != nil {
		return err
	}
	defer members.Close()
	for members.Next() {
		var (
			id string
			m  Member
		)
		if err := members.Scan(&id, &m.Kind, &m.Ref); err != nil {
			return err
		}
		if d := byID[id]; d != nil {
			d.Members = append(d.Members, m)
		}
	}
	return members.Err()
}

// UpdateDataset replaces name, sources, members and hidden parts.
// Keys are changed only through AddKey, SetKeyRetired and DeleteKey.
func (f *ForgeStore) UpdateDataset(ctx context.Context, d Dataset, evs ...Event) error {
	sources, err := json.Marshal(nonNil(d.SourceProjectIDs))
	if err != nil {
		return err
	}
	hidden, err := json.Marshal(nonNilStrings(d.HiddenParts))
	if err != nil {
		return err
	}
	return f.write(ctx, func(tx *sql.Tx) error {
		if err := changeOne(tx.ExecContext(ctx, f.q("UPDATE datasets SET name = ?, source_project_ids = ?, hidden_parts = ? WHERE forge_id = ? AND id = ?"),
			d.Name, string(sources), string(hidden), f.id, d.ID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, f.q("DELETE FROM dataset_members WHERE forge_id = ? AND dataset_id = ?"), f.id, d.ID); err != nil {
			return err
		}
		if err := f.insertMembers(ctx, tx, d.ID, d.Members); err != nil {
			return err
		}
		return f.recordEvents(ctx, tx, d.ID, evs)
	})
}

// AddKey adds a label after the others. ErrConflict: it's there already.
func (f *ForgeStore) AddKey(ctx context.Context, datasetID, key string, evs ...Event) error {
	return f.change(ctx, datasetID, func(tx *sql.Tx) error {
		err := changeOne(tx.ExecContext(ctx, f.q(`INSERT INTO label_keys (forge_id, dataset_id, key, retired, position)
			SELECT ?, ?, ?, 0, COALESCE(MAX(position), -1) + 1 FROM label_keys WHERE forge_id = ? AND dataset_id = ?
			ON CONFLICT (forge_id, dataset_id, key) DO NOTHING`),
			f.id, datasetID, key, f.id, datasetID))
		if errors.Is(err, ErrNotFound) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		return f.recordEvents(ctx, tx, datasetID, evs)
	})
}

func (f *ForgeStore) SetKeyRetired(ctx context.Context, datasetID, key string, retired bool, evs ...Event) error {
	return f.change(ctx, datasetID, func(tx *sql.Tx) error {
		if err := changeOne(tx.ExecContext(ctx, f.q("UPDATE label_keys SET retired = ? WHERE forge_id = ? AND dataset_id = ? AND key = ?"),
			boolInt(retired), f.id, datasetID, key)); err != nil {
			return err
		}
		return f.recordEvents(ctx, tx, datasetID, evs)
	})
}

// DeleteKey removes an unused key. A key that any label uses returns ErrConflict.
func (f *ForgeStore) DeleteKey(ctx context.Context, datasetID, key string, evs ...Event) error {
	return f.change(ctx, datasetID, func(tx *sql.Tx) error {
		// Deleting comes first: it waits for answers with this key that are
		// being saved, which the count then finds.
		if err := changeOne(tx.ExecContext(ctx, f.q("DELETE FROM label_keys WHERE forge_id = ? AND dataset_id = ? AND key = ?"), f.id, datasetID, key)); err != nil {
			return err
		}
		var used int
		if err := tx.QueryRowContext(ctx, f.q("SELECT COUNT(*) FROM answers WHERE forge_id = ? AND dataset_id = ? AND key = ?"), f.id, datasetID, key).Scan(&used); err != nil {
			return err
		}
		if used > 0 {
			return ErrConflict
		}
		return f.recordEvents(ctx, tx, datasetID, evs)
	})
}

// DeleteDataset removes a dataset and everything in it: its labels, members,
// MRs, answers and history. It can't be undone.
func (f *ForgeStore) DeleteDataset(ctx context.Context, datasetID string) error {
	return f.write(ctx, func(tx *sql.Tx) error {
		return changeOne(tx.ExecContext(ctx, f.q("DELETE FROM datasets WHERE forge_id = ? AND id = ?"), f.id, datasetID))
	})
}

// change is write for a change inside one dataset, which can't be deleted
// until it's saved. ErrNotFound: this forge has no such dataset.
func (f *ForgeStore) change(ctx context.Context, datasetID string, fn func(*sql.Tx) error) error {
	return f.write(ctx, func(tx *sql.Tx) error {
		// Before any other lock: deleting a dataset takes them in this order too.
		err := tx.QueryRowContext(ctx, f.q("SELECT id FROM datasets WHERE forge_id = ? AND id = ?"+f.s.keepRow()), f.id, datasetID).Scan(&datasetID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return fn(tx)
	})
}

// changeOne takes the result of a statement that names one row, and returns
// ErrNotFound when there's no such row.
func changeOne(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func nonNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
