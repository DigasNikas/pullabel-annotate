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
func (s *Store) recordEvents(ctx context.Context, tx *sql.Tx, datasetID string, evs []Event) error {
	if len(evs) == 0 {
		return nil
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, s.q("SELECT COALESCE(MAX(seq), 0) FROM dataset_events WHERE dataset_id = ?"), datasetID).Scan(&seq); err != nil {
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
		if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO dataset_events (id, dataset_id, seq, at, actor_id, actor, kind, detail)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`), newID(), datasetID, seq, formatTime(e.At), e.By.ID, e.By.Username, e.Kind, string(b)); err != nil {
			return err
		}
	}
	return nil
}

// ListEvents returns a dataset's history, newest first.
func (s *Store) ListEvents(ctx context.Context, datasetID string) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, s.q(`SELECT at, actor_id, actor, kind, detail FROM dataset_events
		WHERE dataset_id = ? ORDER BY seq DESC`), datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var (
			e          Event
			at, detail string
		)
		if err := rows.Scan(&at, &e.By.ID, &e.By.Username, &e.Kind, &detail); err != nil {
			return nil, err
		}
		if e.At, err = parseTime(at); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(detail), &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
