// Package httpx holds JSON request/response helpers shared by the HTTP packages.
package httpx

import (
	"encoding/json"
	"net/http"
)

const maxBody = 1 << 20

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// WriteError writes {"error": code}.
func WriteError(w http.ResponseWriter, status int, code string) {
	WriteJSON(w, status, map[string]string{"error": code})
}

// ReadJSON decodes a body of at most 1 MiB and rejects unknown fields.
func ReadJSON(r *http.Request, v any) error {
	return ReadJSONLimit(r, v, maxBody)
}

// ReadJSONLimit is ReadJSON with a different size limit, for the few
// endpoints that take large bodies.
func ReadJSONLimit(r *http.Request, v any, limit int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
