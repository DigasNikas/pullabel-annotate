package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/DigasNikas/pullabel-annotate/internal/httpx"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// writeStoreResult maps store errors to API errors, or writes okStatus with an empty body.
func writeStoreResult(w http.ResponseWriter, err error, okStatus int) {
	switch {
	case err == nil:
		w.WriteHeader(okStatus)
	case errors.Is(err, store.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, store.ErrConflict):
		httpx.WriteError(w, http.StatusConflict, "conflict")
	default:
		internalError(w, err)
	}
}

func internalError(w http.ResponseWriter, err error) {
	slog.Error("internal error", "err", err)
	httpx.WriteError(w, http.StatusInternalServerError, "internal")
}
