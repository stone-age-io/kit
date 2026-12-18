package credskeeper

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type routeAnswer struct {
	Answer string `json:"answer"`
}

// Before the first sync there is no session to call with, and Get says so
// rather than sign in with the password itself.
func TestGetBeforeFirstSync(t *testing.T) {
	p, srv := newFakePlatform(t)
	k := newKeeper(t, srv.URL, t.TempDir(), password)

	var out routeAnswer
	if err := k.Get(context.Background(), "/api/me/route", &out); !errors.Is(err, ErrNoSession) {
		t.Fatalf("Get before a sync: %v, want ErrNoSession", err)
	}
	if n := p.count("route") + p.count("password"); n != 0 {
		t.Fatalf("Get before a sync made %d platform calls, want none", n)
	}
}

// Get uses the session the last sync saved, with no password.
func TestGetUsesTheSavedSession(t *testing.T) {
	p, srv := newFakePlatform(t)
	dir := t.TempDir()
	bootstrap(t, srv.URL, dir)
	k := newKeeper(t, srv.URL, dir, "")
	signIns := func() int { return p.count("refresh") + p.count("password") }
	before := signIns()

	var out routeAnswer
	if err := k.Get(context.Background(), "/api/me/route", &out); err != nil {
		t.Fatal(err)
	}
	if out.Answer != "for token-1" {
		t.Fatalf("answer %q, want the token the first sync saved", out.Answer)
	}
	if n := signIns() - before; n != 0 {
		t.Fatalf("Get with a good session signed in again (%d calls)", n)
	}
}

// A 401 means the saved token lapsed: Get syncs once, which signs in again,
// and the retry uses the new token.
func TestGetSyncsOnceWhenTheTokenLapsed(t *testing.T) {
	p, srv := newFakePlatform(t)
	dir := t.TempDir()
	bootstrap(t, srv.URL, dir)
	k := newKeeper(t, srv.URL, dir, password)
	p.set(func(p *fakePlatform) { p.tokens = map[string]bool{} }) // every token lapses

	var out routeAnswer
	if err := k.Get(context.Background(), "/api/me/route", &out); err != nil {
		t.Fatal(err)
	}
	if out.Answer != "for token-2" {
		t.Fatalf("answer %q, want the token the second sign-in made", out.Answer)
	}
	if got := p.count("route"); got != 2 {
		t.Fatalf("route called %d times, want 2 (the refusal and the retry)", got)
	}
	if got := p.count("password"); got != 2 {
		t.Fatalf("signed in with the password %d times, want 2 (bootstrap and the one resync)", got)
	}
}

// A 403 is the route refusing the Thing, not a lapsed token: no sync, and
// the platform's message reaches the caller.
func TestGetReturnsAForbiddenRouteWithoutSyncing(t *testing.T) {
	p, srv := newFakePlatform(t)
	dir := t.TempDir()
	bootstrap(t, srv.URL, dir)
	k := newKeeper(t, srv.URL, dir, password)

	err := k.Get(context.Background(), "/api/me/forbidden", &routeAnswer{})
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "may not read this") {
		t.Fatalf("Get of a forbidden route: %v, want the 403 with its message", err)
	}
	if n := p.count("refresh") + p.count("password"); n != 1 {
		t.Fatalf("%d sign-ins, want only the bootstrap one", n)
	}
}
