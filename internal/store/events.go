package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Actor is who made a change.
type Actor struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// Event is one entry in a dataset's history: a change to its settings,
// labels, raters or MRs. Detail holds what changed, never MR content.
type Event struct {
	At     time.Time
	By     Actor
	Kind   string
	Detail map[string]any
}

// recordEvents appends evs to a dataset's history inside tx, so a change and
// its history entry are saved together or not at all.
func (f *ForgeStore) recordEvents(ctx context.Context, tx *sql.Tx, datasetID string, evs []Event) error {
	if len(evs) == 0 {
		return nil
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, f.q("SELECT COALESCE(MAX(seq), 0) FROM dataset_events WHERE forge_id = ? AND dataset_id = ?"), f.id, datasetID).Scan(&seq); err != nil {
		return err
	}
	for _, e := range evs {
		detail := e.Detail
		if detail == nil {
			detail = map[string]any{}
		}
		b, err := json.Marshal(detail)
		if err != nil {
			return err
		}
		seq++
		if _, err := tx.ExecContext(ctx, f.q(`INSERT INTO dataset_events (forge_id, id, dataset_id, seq, at, actor_id, actor, kind, detail)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`), f.id, newID(), datasetID, seq, formatTime(e.At), e.By.ID, e.By.Username, e.Kind, string(b)); err != nil {
			return err
		}
	}
	return nil
}

// ListEvents returns a dataset's history, newest first.
func (f *ForgeStore) ListEvents(ctx context.Context, datasetID string) ([]Event, error) {
	out := []Event{}
	err := f.read(ctx, func(db querier) error {
		rows, err := db.QueryContext(ctx, f.q(`SELECT at, actor_id, actor, kind, detail FROM dataset_events
			WHERE forge_id = ? AND dataset_id = ? ORDER BY seq DESC`), f.id, datasetID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				e          Event
				at, detail string
			)
			if err := rows.Scan(&at, &e.By.ID, &e.By.Username, &e.Kind, &detail); err != nil {
				return err
			}
			if e.At, err = parseTime(at); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(detail), &e.Detail); err != nil {
				return err
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}
