package httpapi

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestDrainGate(t *testing.T) {
	var draining atomic.Bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	h := DrainGate(&draining, next)
	get := func(path string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code
	}
	if get("/readyz") != 200 || get("/api/config") != 200 {
		t.Fatal("not draining: everything passes through")
	}
	draining.Store(true)
	if get("/readyz") != 503 {
		t.Fatal("draining: readyz must fail")
	}
	if get("/api/config") != 200 {
		t.Fatal("draining: other requests still served")
	}
}
