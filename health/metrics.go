package health

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// MetricsHandler serves GET /metrics from g.
//
// An empty token leaves it open, which is right on a private network or behind
// a scraper-only listener. A non-empty token is required as a Bearer token or
// as the password of Basic auth, whichever the scraper can send; Prometheus
// supports both. The comparison is constant-time.
func MetricsHandler(g prometheus.Gatherer, token string) http.Handler {
	h := promhttp.HandlerFor(g, promhttp.HandlerOpts{})
	if token == "" {
		return h
	}
	want := []byte(token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if TokenMatches(r, want) {
			h.ServeHTTP(w, r)
			return
		}
		// Advertise Basic so a browser offers a prompt.
		w.Header().Set("WWW-Authenticate", `Basic realm="metrics"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	})
}

// TokenMatches reports whether r carries want as a Bearer token or as a Basic
// auth password. It is exported for apps that serve metrics from their own
// router, such as a PocketBase route.
func TokenMatches(r *http.Request, want []byte) bool {
	if _, pass, ok := r.BasicAuth(); ok {
		if subtle.ConstantTimeCompare([]byte(pass), want) == 1 {
			return true
		}
	}
	if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if subtle.ConstantTimeCompare([]byte(bearer), want) == 1 {
			return true
		}
	}
	return false
}
