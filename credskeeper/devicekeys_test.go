package credskeeper

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	natsjwt "github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"

	"github.com/stone-age-io/kit/health"
)

// enroll is the fake POST /api/me/keys: Thing auth, no record id. It answers
// 200 for the key already enrolled, 409 for a different one, and otherwise
// stores the key, signs a JWT for it and moves `updated`, as pb-nats does.
func (p *fakePlatform) enroll(w http.ResponseWriter, r *http.Request) {
	p.calls["enroll"]++
	if !p.tokens[r.Header.Get("Authorization")] {
		http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
		return
	}
	if p.keysDown {
		http.Error(w, `{"message":"down"}`, http.StatusServiceUnavailable)
		return
	}
	var body map[string]string
	_ = json.NewDecoder(r.Body).Decode(&body)
	pub := body["nats_public_key"]
	switch {
	case p.publicKey == pub:
	case p.publicKey != "":
		http.Error(w, `{"message":"a different key is enrolled"}`, http.StatusConflict)
		return
	default:
		p.publicKey = pub
		p.jwt = signUserJWT(pub)
		p.updated = time.Now().UTC().Format("2006-01-02 15:04:05.000Z")
	}
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

func signUserJWT(pub string) string {
	acc, _ := nkeys.CreateAccount()
	c := natsjwt.NewUserClaims(pub)
	tok, err := c.Encode(acc)
	if err != nil {
		panic(err)
	}
	return tok
}

// revoke is the platform's Revoke on a device-held key: it empties public_key
// and jwt, and the device enrolls a new one.
func (p *fakePlatform) revoke() {
	p.set(func(p *fakePlatform) {
		p.publicKey, p.jwt = "", ""
		p.updated = "2026-11-22 09:00:00.000Z"
	})
}

func newDeviceFake(t *testing.T) (*fakePlatform, string) {
	p, srv := newFakePlatform(t)
	p.set(func(p *fakePlatform) { p.deviceKey = true })
	return p, srv.URL
}

func seedPub(t *testing.T, dir string) string {
	t.Helper()
	kp, err := nkeys.FromSeed([]byte(strings.TrimSpace(readFile(t, filepath.Join(dir, "user.nk")))))
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := kp.PublicKey()
	return pub
}

// A first sync makes the key pair, writes the seed before it enrolls, and
// builds the creds file from the platform's JWT and the local seed.
func TestDeviceKeyFirstSyncEnrolls(t *testing.T) {
	p, url := newDeviceFake(t)
	dir := t.TempDir()
	k := newKeeper(t, url, dir, password)

	if err := k.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	pub := seedPub(t, dir)
	if pub != p.publicKey {
		t.Fatalf("enrolled %s, seed is for %s", p.publicKey, pub)
	}
	creds := readFile(t, k.cfg.CredsFile)
	if !strings.Contains(creds, p.jwt) || !strings.Contains(creds, strings.TrimSpace(readFile(t, filepath.Join(dir, "user.nk")))) {
		t.Fatalf("creds file is not the platform JWT and the local seed:\n%s", creds)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(dir, "user.nk")); fi.Mode().Perm() != 0o600 {
			t.Fatalf("seed mode = %04o, want 0600", fi.Mode().Perm())
		}
	}
	// The session holds the revision after enrollment, so the next sync
	// does not fetch again.
	if err := newKeeper(t, url, dir, "").Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.count("enroll") != 1 || p.count("fetch") != 2 {
		t.Fatalf("calls = %v", p.calls)
	}
}

// A Revoke empties the key. The keeper never sends the old key again: it
// makes a new pair and enrolls that.
func TestDeviceKeyRevokeEnrollsANewKey(t *testing.T) {
	p, url := newDeviceFake(t)
	dir := t.TempDir()
	bootstrap(t, url, dir)
	old := seedPub(t, dir)

	p.revoke()
	k := newKeeper(t, url, dir, "")
	if err := k.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if now := seedPub(t, dir); now == old || now != p.publicKey {
		t.Fatalf("old %s, seed %s, enrolled %s", old, now, p.publicKey)
	}
	if !strings.Contains(readFile(t, k.cfg.CredsFile), p.jwt) {
		t.Fatal("creds file does not carry the new JWT")
	}
}

// A key this host did not make stops the keeper, and the seed it would have
// needed is never generated over it.
func TestDeviceKeyForeignKeyStops(t *testing.T) {
	p, url := newDeviceFake(t)
	other, _ := nkeys.CreateUser()
	otherPub, _ := other.PublicKey()
	p.set(func(p *fakePlatform) { p.publicKey, p.jwt = otherPub, signUserJWT(otherPub) })

	dir := t.TempDir()
	k := newKeeper(t, url, dir, password)
	err := k.Sync(context.Background())
	if !errors.Is(err, ErrForeignKey) {
		t.Fatalf("err = %v, want ErrForeignKey", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "user.nk")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a seed was made over a key the platform already holds")
	}
	if p.count("enroll") != 0 {
		t.Fatalf("calls = %v", p.calls)
	}
	got := check(t, k, "platform")
	if got.State != health.StateWarn || !strings.Contains(got.Fix, "revokes the NATS key") {
		t.Fatalf("platform = %+v", got)
	}
}

// A seed lost after enrollment is the same case: the platform's key is not
// one this host holds.
func TestDeviceKeyDeletedSeedStops(t *testing.T) {
	p, url := newDeviceFake(t)
	dir := t.TempDir()
	bootstrap(t, url, dir)
	if err := os.Remove(filepath.Join(dir, "user.nk")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "user.creds")); err != nil {
		t.Fatal(err)
	}

	err := newKeeper(t, url, dir, "").Sync(context.Background())
	if !errors.Is(err, ErrForeignKey) || !strings.Contains(err.Error(), "no seed") {
		t.Fatalf("err = %v", err)
	}
	if p.count("enroll") != 1 {
		t.Fatalf("the keeper enrolled over a key it lost: %v", p.calls)
	}
}

// A crash between writing the seed and enrolling it leaves a seed nobody
// enrolled. The next sync finds the platform empty and makes another.
func TestDeviceKeyFailedEnrollmentMakesANewKeyNextTime(t *testing.T) {
	p, url := newDeviceFake(t)
	p.set(func(p *fakePlatform) { p.keysDown = true })
	dir := t.TempDir()

	if err := newKeeper(t, url, dir, password).Sync(context.Background()); err == nil {
		t.Fatal("sync succeeded with the enrollment route down")
	}
	orphan := seedPub(t, dir)
	if fileExists(filepath.Join(dir, "user.creds")) {
		t.Fatal("a creds file was written for a key nobody enrolled")
	}

	p.set(func(p *fakePlatform) { p.keysDown = false })
	if err := newKeeper(t, url, dir, password).Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if now := seedPub(t, dir); now == orphan || now != p.publicKey {
		t.Fatalf("orphan %s, seed %s, enrolled %s", orphan, now, p.publicKey)
	}
}

// Another client enrolls first, between this keeper's read and its enroll
// (ADR 0009 §6). The platform answers 409 and the keeper stops.
func TestDeviceKeyLosingTheEnrollmentRaceStops(t *testing.T) {
	p, url := newDeviceFake(t)
	dir := t.TempDir()
	k := newKeeper(t, url, dir, password)

	// Enroll someone else's key as soon as this keeper has read an empty one.
	other, _ := nkeys.CreateUser()
	otherPub, _ := other.PublicKey()
	k.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == keysPath {
			p.set(func(p *fakePlatform) { p.publicKey, p.jwt = otherPub, signUserJWT(otherPub) })
		}
		return http.DefaultTransport.RoundTrip(r)
	})

	if err := k.Sync(context.Background()); !errors.Is(err, ErrForeignKey) {
		t.Fatalf("err = %v, want ErrForeignKey", err)
	}
	if fileExists(k.cfg.CredsFile) {
		t.Fatal("a creds file was written after losing the enrollment")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
