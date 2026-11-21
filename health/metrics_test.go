package health

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestMetricsHandlerToken(t *testing.T) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewCounter(prometheus.CounterOpts{Name: "kit_test_total"}))

	cases := []struct {
		name  string
		token string
		auth  func(*http.Request)
		want  int
	}{
		{"open when no token is set", "", func(*http.Request) {}, 200},
		{"refused without credentials", "s3cret", func(*http.Request) {}, 401},
		{"bearer", "s3cret", func(r *http.Request) { r.Header.Set("Authorization", "Bearer s3cret") }, 200},
		{"basic password", "s3cret", func(r *http.Request) { r.SetBasicAuth("prometheus", "s3cret") }, 200},
		{"wrong bearer", "s3cret", func(r *http.Request) { r.Header.Set("Authorization", "Bearer nope") }, 401},
		{"a prefix of the token is not the token", "s3cret", func(r *http.Request) { r.Header.Set("Authorization", "Bearer s3c") }, 401},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
			tc.auth(req)
			rec := httptest.NewRecorder()
			MetricsHandler(reg, tc.token).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if rec.Code == 401 && rec.Header().Get("WWW-Authenticate") == "" {
				t.Error("a 401 should advertise Basic, so a browser prompts")
			}
		})
	}
}
