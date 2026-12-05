package httpapi

import (
	"bufio"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// exportRow is format 1 of the dataset export. Field order is part of the format.
type exportRow struct {
	Format    int    `json:"format"`
	Dataset   string `json:"dataset"`
	Forge     string `json:"forge"`
	ProjectID int64  `json:"project_id"`
	MRIID     int64  `json:"mr_iid"`
	MergeSHA  string `json:"merge_sha"`
	Rater     string `json:"rater"`
	Label     string `json:"label"`
	LabeledAt string `json:"labeled_at"`
	SampledBy string `json:"sampled_by"`
}

func (s *server) exportRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/datasets/{id}/export", req(http.HandlerFunc(s.export)))
}

func (s *server) export(w http.ResponseWriter, r *http.Request) {
	_, d, role, ok := s.loadDataset(w, r)
	if !ok {
		return
	}
	if !canManage(role) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="`+d.ID+`.jsonl"`)
	w.WriteHeader(http.StatusOK)
	buf := bufio.NewWriter(w)
	enc := json.NewEncoder(buf)
	err := s.st.ExportRows(r.Context(), d.ID, func(row store.ExportRow) error {
		return enc.Encode(exportRow{
			Format:    1,
			Dataset:   d.Name,
			Forge:     "gitlab",
			ProjectID: row.ProjectID,
			MRIID:     row.MRIID,
			MergeSHA:  row.MergeSHA,
			Rater:     "gitlab:" + strconv.FormatInt(row.RaterID, 10),
			Label:     row.Key,
			LabeledAt: row.LabeledAt.UTC().Format(time.RFC3339),
			SampledBy: row.SampledBy,
		})
	})
	if err != nil {
		// Headers are already sent; the truncated body is the only signal left.
		log.Printf("export %s: %v", d.ID, err)
		return
	}
	buf.Flush()
}
