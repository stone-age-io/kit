package healthtest_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stone-age-io/kit/health"
	"github.com/stone-age-io/kit/health/healthtest"
)

func fixed(res health.Result) health.Func {
	return func(context.Context) health.Result { return res }
}

// The kit's own engine conforms in every state a probe can see.
func TestKitHealthConforms(t *testing.T) {
	t.Run("before the first probe", func(t *testing.T) {
		healthtest.Conform(t, health.NewProber(&health.Registry{}, "v1", time.Hour, time.Second).Handler())
	})

	cases := map[string][]health.Result{
		"empty":         nil,
		"ready":         {health.OK("a"), health.Skip("b")},
		"with warnings": {health.OK("a"), health.Warn("b", "fix")},
		"failing":       {health.Fail("a", "fix"), health.Warn("b", "fix")},
		"only skipped":  {health.Skip("a")},
	}
	for name, results := range cases {
		t.Run(name, func(t *testing.T) {
			var reg health.Registry
			for i, res := range results {
				reg.Register(string(rune('z'-i)), fixed(res))
			}
			p := health.NewProber(&reg, "v1", time.Hour, time.Second)
			p.Start(t.Context())
			healthtest.Conform(t, p.Handler())
		})
	}
}

func TestCheckRejects(t *testing.T) {
	json := http.Header{"Content-Type": {"application/json"}, "Cache-Control": {"no-store"}}
	good := `{"ready":true,"state":"ok","version":"v1","uptime":"1s","took":"1ms","checked":"2026-11-21T00:00:00Z","checks":[{"name":"a","state":"ok"}]}`

	if err := healthtest.Check(200, json, []byte(good)); err != nil {
		t.Fatalf("a correct body was refused: %v", err)
	}

	cases := []struct {
		name   string
		status int
		header http.Header
		body   string
	}{
		{"cacheable", 200, http.Header{"Content-Type": {"application/json"}}, good},
		{"503 while ready", 503, json, good},
		{"200 while failing", 200, json, `{"ready":false,"state":"fail","version":"v1","uptime":"1s","took":"1ms","checked":"2026-11-21T00:00:00Z","checks":[{"name":"a","state":"fail"}]}`},
		{"ready with a failed check", 200, json, `{"ready":true,"state":"fail","version":"v1","uptime":"1s","took":"1ms","checked":"2026-11-21T00:00:00Z","checks":[{"name":"a","state":"fail"}]}`},
		{"unknown state", 200, json, `{"ready":true,"state":"good","version":"v1","uptime":"1s","took":"1ms","checked":"2026-11-21T00:00:00Z","checks":[]}`},
		{"state is not the worst", 200, json, `{"ready":true,"state":"ok","version":"v1","uptime":"1s","took":"1ms","checked":"2026-11-21T00:00:00Z","checks":[{"name":"a","state":"warn"}]}`},
		{"checked is not a time", 200, json, `{"ready":true,"state":"ok","version":"v1","uptime":"1s","took":"1ms","checked":"yesterday","checks":[]}`},
		{"unsorted", 200, json, `{"ready":true,"state":"ok","version":"v1","uptime":"1s","took":"1ms","checked":"2026-11-21T00:00:00Z","checks":[{"name":"b","state":"ok"},{"name":"a","state":"ok"}]}`},
		{"unprobed but ready", 200, json, `{"ready":true,"state":"ok","checks":[],"detail":"x"}`},
		{"unprobed with no reason", 503, json, `{"ready":false,"state":"fail","checks":[]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := healthtest.Check(tc.status, tc.header, []byte(tc.body)); err == nil {
				t.Fatal("accepted a body that breaks the format")
			}
		})
	}
}
