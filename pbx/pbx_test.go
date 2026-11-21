package pbx

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/stone-age-io/kit/health"
	"github.com/stone-age-io/kit/health/healthtest"
)

func newApp(t *testing.T) *tests.TestApp {
	t.Helper()
	// A fresh data directory, not PocketBase's bundled test data: that database
	// carries migrations from PocketBase's own history that no binary registers.
	app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)
	return app
}

// serve registers routes on a fresh router and returns its handler.
func serve(t *testing.T, app core.App, register func(se *core.ServeEvent)) http.Handler {
	t.Helper()
	r, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	register(&core.ServeEvent{App: app, Router: r})
	mux, err := r.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	return mux
}

func get(h http.Handler, path string) (*httptest.ResponseRecorder, string) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := io.ReadAll(rec.Body)
	return rec, string(body)
}

func TestChecks(t *testing.T) {
	app := newApp(t)
	ctx := context.Background()

	if res := Database(app)(ctx); res.State != health.StateOK {
		t.Errorf("Database = %+v, want ok", res)
	}
	if res := Schema(app, "users")(ctx); res.State != health.StateOK {
		t.Errorf("Schema(users) = %+v, want ok", res)
	}
	if res := Schema(app, "users", "no_such_collection")(ctx); res.State != health.StateFail {
		t.Errorf("Schema with a missing collection = %+v, want fail", res)
	}
	if res := SchemaVersion(app)(ctx); res.State != health.StateOK {
		t.Errorf("SchemaVersion = %+v, want ok", res)
	}

	// A migration the binary does not know: the database is ahead of it.
	if _, err := app.DB().NewQuery("INSERT INTO {{_migrations}} (file, applied) VALUES ('9999999999_from_the_future.go', 1)").Execute(); err != nil {
		t.Fatal(err)
	}
	res := SchemaVersion(app)(ctx)
	if res.State != health.StateFail || !strings.Contains(res.Detail, "from_the_future") {
		t.Errorf("SchemaVersion after a newer migration = %+v, want fail naming it", res)
	}
}

func TestEnforceEmailVisibility(t *testing.T) {
	app := newApp(t)
	EnforceEmailVisibility(app, "users")

	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	rec := core.NewRecord(users)
	rec.SetEmail("kit-test@example.com")
	rec.SetPassword("1234567890")
	if err := app.Save(rec); err != nil {
		t.Fatal(err)
	}
	if !rec.EmailVisibility() {
		t.Error("a new user's email should be visible")
	}
}

func TestServeReadyConforms(t *testing.T) {
	app := newApp(t)
	var reg health.Registry
	reg.Register("database", Database(app))
	p := health.NewProber(&reg, "v1", time.Hour, time.Second)

	h := serve(t, app, func(se *core.ServeEvent) { ServeReady(se, p) })
	healthtest.Conform(t, readyAt(h)) // before the first probe
	p.Start(t.Context())
	healthtest.Conform(t, readyAt(h))
}

// readyAt adapts a router so Conform's request reaches /api/ready on it.
func readyAt(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/api/ready"
		h.ServeHTTP(w, r)
	})
}

func TestServeMetricsToken(t *testing.T) {
	app := newApp(t)
	h := serve(t, app, func(se *core.ServeEvent) { ServeMetrics(se, prometheus.NewRegistry(), "s3cret") })

	if rec, _ := get(h, "/metrics"); rec.Code != 401 {
		t.Errorf("no token: status = %d, want 401", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer s3cret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("with token: status = %d, want 200", rec.Code)
	}
}

func TestServeSPA(t *testing.T) {
	app := newApp(t)
	ui := fstest.MapFS{
		"index.html":    {Data: []byte("<html>console</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	h := serve(t, app, func(se *core.ServeEvent) { ServeSPA(se, ui) })

	cases := []struct {
		path     string
		wantCode int
		wantBody string
	}{
		{"/", 200, "console"},
		{"/assets/app.js", 200, "console.log"},
		{"/things/KI-9KD-4PX", 200, "console"}, // a client-side route
		{"/assets/missing.js", 404, ""},        // a real missing asset
		{"/api/unknown", 404, ""},              // never the console under /api/
		{"/_/unknown", 404, ""},
	}
	for _, tc := range cases {
		rec, body := get(h, tc.path)
		if rec.Code != tc.wantCode {
			t.Errorf("GET %s: status = %d, want %d", tc.path, rec.Code, tc.wantCode)
		}
		if tc.wantBody != "" && !strings.Contains(body, tc.wantBody) {
			t.Errorf("GET %s: body = %q, want it to contain %q", tc.path, body, tc.wantBody)
		}
		if tc.wantCode == 404 && strings.Contains(body, "<html>") {
			t.Errorf("GET %s: answered a 404 with the console", tc.path)
		}
	}
}

func TestBranding(t *testing.T) {
	app := newApp(t)

	t.Run("no overlay", func(t *testing.T) {
		h := serve(t, app, func(se *core.ServeEvent) { Branding(se, "", nil) })
		if rec, body := get(h, "/branding/theme.css"); rec.Code != 200 || body != "" {
			t.Errorf("theme.css: %d %q, want an empty 200", rec.Code, body)
		}
		if rec, body := get(h, "/branding/branding.json"); rec.Code != 200 || body != "{}" {
			t.Errorf("branding.json: %d %q, want {}", rec.Code, body)
		}
		if rec, _ := get(h, "/branding/logo.svg"); rec.Code != 404 {
			t.Errorf("logo.svg: %d, want 404", rec.Code)
		}
	})

	t.Run("overlay", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "theme.css"), []byte(":root{--p:red}"), 0o644); err != nil {
			t.Fatal(err)
		}
		secret := filepath.Join(filepath.Dir(dir), "secret.txt")
		_ = os.WriteFile(secret, []byte("nope"), 0o644)
		t.Cleanup(func() { _ = os.Remove(secret) })

		h := serve(t, app, func(se *core.ServeEvent) { Branding(se, dir, nil) })
		if rec, body := get(h, "/branding/theme.css"); rec.Code != 200 || !strings.Contains(body, "--p:red") {
			t.Errorf("theme.css: %d %q, want the overlay", rec.Code, body)
		}
		if rec, body := get(h, "/branding/branding.json"); rec.Code != 200 || body != "{}" {
			t.Errorf("branding.json not in the overlay: %d %q, want the {} default", rec.Code, body)
		}
		if rec, body := get(h, "/branding/..%2fsecret.txt"); rec.Code != 404 || strings.Contains(body, "nope") {
			t.Errorf("path traversal: %d %q, want 404", rec.Code, body)
		}
	})
}
