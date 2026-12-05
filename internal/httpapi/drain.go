package httpapi

import (
	"net/http"
	"sync/atomic"
)

// DrainGate fails /readyz once draining is set, so load balancers and
// Kubernetes stop routing new traffic before the server shuts down. Every
// other request is still served.
func DrainGate(draining *atomic.Bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" && draining.Load() {
			http.Error(w, "shutting down", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}
