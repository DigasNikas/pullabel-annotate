package store

import (
	"context"
	"database/sql"
	"encoding/json"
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
func (s *Store) CreateDataset(ctx context.Context, d Dataset, evs ...Event) (Dataset, error) {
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Dataset{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, s.q(`INSERT INTO datasets
		(id, name, owner_id, source_project_ids, hidden_parts, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`),
		d.ID, d.Name, d.OwnerID, string(sources), string(hidden), formatTime(d.CreatedAt))
	if err != nil {
		return Dataset{}, err
	}
	for i, k := range d.Keys {
		if _, err := tx.ExecContext(ctx, s.q("INSERT INTO label_keys (dataset_id, key, retired, position) VALUES (?, ?, 0, ?)"), d.ID, k.Key, i); err != nil {
			return Dataset{}, err
		}
	}
	if err := s.insertMembers(ctx, tx, d.ID, d.Members); err != nil {
		return Dataset{}, err
	}
	if err := s.recordEvents(ctx, tx, d.ID, evs); err != nil {
		return Dataset{}, err
	}
	return d, tx.Commit()
}

func (s *Store) insertMembers(ctx context.Context, tx *sql.Tx, id string, members []Member) error {
	for _, m := range members {
		if _, err := tx.ExecContext(ctx, s.q("INSERT INTO dataset_members (dataset_id, kind, ref) VALUES (?, ?, ?)"), id, m.Kind, m.Ref); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) GetDataset(ctx context.Context, id string) (Dataset, error) {
	ds, err := s.queryDatasets(ctx, "WHERE id = ?", id)
	if err != nil {
		return Dataset{}, err
	}
	if len(ds) == 0 {
		return Dataset{}, ErrNotFound
	}
	return ds[0], nil
}

func (s *Store) ListDatasets(ctx context.Context) ([]Dataset, error) {
	return s.queryDatasets(ctx, "")
}

func (s *Store) queryDatasets(ctx context.Context, where string, args ...any) ([]Dataset, error) {
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT id, name, owner_id, source_project_ids, hidden_parts, created_at
		FROM datasets `+where+` ORDER BY created_at, id`), args...)
	if err != nil {
		return nil, err
	}
	var out []Dataset
	for rows.Next() {
		var (
			d                    Dataset
			sources, hidden, cAt string
		)
		if err := rows.Scan(&d.ID, &d.Name, &d.OwnerID, &sources, &hidden, &cAt); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal([]byte(sources), &d.SourceProjectIDs); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal([]byte(hidden), &d.HiddenParts); err != nil {
			rows.Close()
			return nil, err
		}
		d.HiddenParts = nonNilStrings(d.HiddenParts)
		if d.CreatedAt, err = parseTime(cAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.loadKeysAndMembers(ctx, out, where, args...); err != nil {
		return nil, err
	}
	return out, nil
}

// loadKeysAndMembers fills in the keys and members of datasets, which were
// read with the same where clause: two queries, however many datasets.
func (s *Store) loadKeysAndMembers(ctx context.Context, datasets []Dataset, where string, args ...any) error {
	byID := make(map[string]*Dataset, len(datasets))
	for i := range datasets {
		datasets[i].Keys, datasets[i].Members = nil, nil
		byID[datasets[i].ID] = &datasets[i]
	}
	if len(datasets) == 0 {
		return nil
	}
	in := "(SELECT id FROM datasets " + where + ")"
	rows, err := s.db.QueryContext(ctx, s.q("SELECT dataset_id, key, retired FROM label_keys WHERE dataset_id IN "+in+" ORDER BY dataset_id, position"), args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var (
			id      string
			k       Key
			retired int
		)
		if err := rows.Scan(&id, &k.Key, &retired); err != nil {
			rows.Close()
			return err
		}
		k.Retired = retired == 1
		if d := byID[id]; d != nil {
			d.Keys = append(d.Keys, k)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = s.db.QueryContext(ctx, s.q("SELECT dataset_id, kind, ref FROM dataset_members WHERE dataset_id IN "+in+" ORDER BY dataset_id, kind, ref"), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id string
			m  Member
		)
		if err := rows.Scan(&id, &m.Kind, &m.Ref); err != nil {
			return err
		}
		if d := byID[id]; d != nil {
			d.Members = append(d.Members, m)
		}
	}
	return rows.Err()
}

// UpdateDataset replaces name, sources and members.
// Keys are changed only through AddKey, SetKeyRetired and DeleteKey.
func (s *Store) UpdateDataset(ctx context.Context, d Dataset, evs ...Event) error {
	sources, err := json.Marshal(nonNil(d.SourceProjectIDs))
	if err != nil {
		return err
	}
	hidden, err := json.Marshal(nonNilStrings(d.HiddenParts))
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, s.q(`UPDATE datasets SET name = ?, source_project_ids = ?, hidden_parts = ? WHERE id = ?`),
		d.Name, string(sources), string(hidden), d.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, s.q("DELETE FROM dataset_members WHERE dataset_id = ?"), d.ID); err != nil {
		return err
	}
	if err := s.insertMembers(ctx, tx, d.ID, d.Members); err != nil {
		return err
	}
	if err := s.recordEvents(ctx, tx, d.ID, evs); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) AddKey(ctx context.Context, datasetID, key string, evs ...Event) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, s.q("SELECT COUNT(*) FROM datasets WHERE id = ?"), datasetID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}
	if err := tx.QueryRowContext(ctx, s.q("SELECT COUNT(*) FROM label_keys WHERE dataset_id = ? AND key = ?"), datasetID, key).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return ErrConflict
	}
	_, err = tx.ExecContext(ctx, s.q(`INSERT INTO label_keys (dataset_id, key, retired, position)
		SELECT ?, ?, 0, COALESCE(MAX(position), -1) + 1 FROM label_keys WHERE dataset_id = ?`), datasetID, key, datasetID)
	if err != nil {
		return err
	}
	if err := s.recordEvents(ctx, tx, datasetID, evs); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SetKeyRetired(ctx context.Context, datasetID, key string, retired bool, evs ...Event) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, s.q("UPDATE label_keys SET retired = ? WHERE dataset_id = ? AND key = ?"), boolInt(retired), datasetID, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := s.recordEvents(ctx, tx, datasetID, evs); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteKey removes an unused key. A key that any label uses returns ErrConflict.
func (s *Store) DeleteKey(ctx context.Context, datasetID, key string, evs ...Event) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var used int
	if err := tx.QueryRowContext(ctx, s.q("SELECT COUNT(*) FROM labels WHERE dataset_id = ? AND key = ?"), datasetID, key).Scan(&used); err != nil {
		return err
	}
	if used > 0 {
		return ErrConflict
	}
	res, err := tx.ExecContext(ctx, s.q("DELETE FROM label_keys WHERE dataset_id = ? AND key = ?"), datasetID, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := s.recordEvents(ctx, tx, datasetID, evs); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteDataset removes a dataset and everything in it: its labels, members,
// MRs, answers and history. It can't be undone.
func (s *Store) DeleteDataset(ctx context.Context, datasetID string) error {
	res, err := s.db.ExecContext(ctx, s.q("DELETE FROM datasets WHERE id = ?"), datasetID)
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
