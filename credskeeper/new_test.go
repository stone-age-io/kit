package credskeeper

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// An application fills Config itself (ADR 0009 §2). New refuses what
// ConfigFromEnv refuses, and fills the same defaults.
func TestNewChecksAndDefaults(t *testing.T) {
	base := Config{URL: "https://platform.example.com", Identity: identity, CredsFile: "/data/creds/user.creds"}
	k, err := New(base, nil, NewMetrics(prometheus.NewRegistry()))
	if err != nil {
		t.Fatal(err)
	}
	if k.cfg.SessionFile != filepath.Join("/data/creds", "platform-session.json") || k.cfg.CredsMode != 0o600 || k.cfg.SyncInterval != 5*time.Minute {
		t.Fatalf("defaults = %+v", k.cfg)
	}

	for _, tc := range []struct {
		name    string
		edit    func(*Config)
		wantErr string
	}{
		{"no url", func(c *Config) { c.URL = "" }, "URL is required"},
		{"http refused", func(c *Config) { c.URL = "http://platform.example.com" }, "https"},
		{"no identity", func(c *Config) { c.Identity = "" }, "identity"},
		{"no creds path", func(c *Config) { c.CredsFile = "" }, "creds file"},
		{"world readable", func(c *Config) { c.CredsMode = 0o644 }, "other users"},
		{"negative interval", func(c *Config) { c.SyncInterval = -time.Second }, "positive"},
		{"session is creds", func(c *Config) { c.SessionFile = c.CredsFile }, "session file"},
		{"session is seed", func(c *Config) { c.SessionFile = "/data/creds/user.nk" }, "seed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			tc.edit(&c)
			if _, err := New(c, nil, NewMetrics(prometheus.NewRegistry())); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}

	c := base
	c.URL, c.AllowInsecure = "http://localhost:8090", true
	if _, err := New(c, nil, NewMetrics(prometheus.NewRegistry())); err != nil {
		t.Fatalf("http with AllowInsecure: %v", err)
	}
}

// A first start: the application waits until the first sync has written
// the creds file, then connects.
func TestWaitForCredsReturnsWhenTheFirstSyncLands(t *testing.T) {
	_, srv := newFakePlatform(t)
	k := newKeeper(t, srv.URL, t.TempDir(), password)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go k.Run(ctx)
	if err := k.WaitForCreds(ctx); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, k.cfg.CredsFile); got != "CREDS-1" {
		t.Fatalf("creds file = %q", got)
	}
}

// A restart during a platform outage still starts, on the file the last
// run left.
func TestWaitForCredsUsesTheFileOnDisk(t *testing.T) {
	p, srv := newFakePlatform(t)
	dir := t.TempDir()
	bootstrap(t, srv.URL, dir)
	p.set(func(p *fakePlatform) { p.down = true })

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := newKeeper(t, srv.URL, dir, "").WaitForCreds(ctx); err != nil {
		t.Fatal(err)
	}
}

// A first start with the platform down waits until the caller gives up, and
// says what it was waiting for.
func TestWaitForCredsEndsWithTheContext(t *testing.T) {
	p, srv := newFakePlatform(t)
	p.set(func(p *fakePlatform) { p.down = true })
	k := newKeeper(t, srv.URL, t.TempDir(), password)

	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	go k.Run(ctx)
	err := k.WaitForCreds(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), k.cfg.CredsFile) {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(k.cfg.CredsFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("a creds file appeared with the platform down")
	}
}
