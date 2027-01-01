package httpapi

import (
	"bufio"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// exportFormat goes up when rows change. docs/export-format.md describes it.
const exportFormat = 4

// exportRow is one line of the export. Field order is part of the format, and
// what doesn't apply is null.
type exportRow struct {
	Format    int     `json:"format"`
	Dataset   string  `json:"dataset"`
	Forge     string  `json:"forge"`
	ForgeURL  string  `json:"forge_url"`
	ProjectID int64   `json:"project_id"`
	MRIID     int64   `json:"mr_iid"`
	MergeSHA  string  `json:"merge_sha"`
	HeadSHA   string  `json:"head_sha"`
	BaseSHA   *string `json:"base_sha"`
	Rater     string  `json:"rater"`
	Label     *string `json:"label"`
	LabeledAt *string `json:"labeled_at"`
	Skipped   bool    `json:"skipped"`
	SkippedAt *string `json:"skipped_at"`
	SampledBy string  `json:"sampled_by"`
}

func (s *server) exportRoutes(mux *routeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/datasets/{id}/export", req(http.HandlerFunc(s.export)))
}

func (s *server) export(w http.ResponseWriter, r *http.Request) {
	u, d, _, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(u, d) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	p, err := s.st.Progress(r.Context(), d.ID, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if !canExport(u, d, p) {
		httpx.WriteError(w, http.StatusForbidden, "finish_labeling_first")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="`+d.ID+`.jsonl"`)
	w.WriteHeader(http.StatusOK)
	buf := bufio.NewWriter(w)
	enc := json.NewEncoder(buf)
	err = s.st.ExportRows(r.Context(), d.ID, func(row store.ExportRow) error {
		out := exportRow{
			Format:    exportFormat,
			Dataset:   d.Name,
			Forge:     s.conn.Kind,
			ForgeURL:  s.conn.URL,
			ProjectID: row.ProjectID,
			MRIID:     row.MRIID,
			MergeSHA:  row.MergeSHA,
			HeadSHA:   row.HeadSHA,
			BaseSHA:   orNull(row.BaseSHA),
			Rater:     s.conn.Kind + ":" + strconv.FormatInt(row.RaterID, 10),
			Skipped:   row.Skipped,
			SampledBy: row.SampledBy,
		}
		at := row.At.UTC().Format(time.RFC3339)
		if row.Skipped {
			out.SkippedAt = &at
		} else {
			out.Label, out.LabeledAt = &row.Key, &at
		}
		return enc.Encode(out)
	})
	if err != nil {
		// Headers are already sent; the truncated body is the only signal left.
		slog.Error("export failed", "dataset", d.ID, "err", err)
		return
	}
	buf.Flush()
}

func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
