// Package credskeeper keeps one NATS creds file current for one Thing on the
// Stone-Age.io platform. ADR 0007 in the services repository decided the
// lifecycle, and ADR 0009 in platform-docs moved it here, so an application
// can run it in its own process. The creds-keeper binary in the services
// repository runs it for programs that cannot link Go.
//
// It talks only HTTPS to the platform, never NATS. Every sync does the same
// three steps, which is also how it bootstraps:
//
//  1. Authenticate: auth-refresh with the saved session token. Only when the
//     platform rejects the token, sign in with the password, if one is set.
//  2. Probe: read only the credential's `updated` time (?fields=updated).
//  3. Fetch: read the full credential and write the creds file, but only
//     when the revision changed or the file is missing.
//
// So the private key crosses the network only when it changed. No call
// expands a relation: PocketBase doesn't apply ?fields= to auth responses,
// so an auth call with expand=nats_user would return the key every time.
//
// A NATS identity made with device_key holds no private key on the platform.
// The keeper then makes the key pair, enrolls the public half, and builds the
// creds file from the platform's JWT and its own seed (devicekeys.go).
package credskeeper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/stone-age-io/kit/health"
)

// The platform's schema: a Thing authenticates against `things`, and its
// NATS identity is the `nats_users` record its `nats_user` relation names.
const (
	thingsPath    = "/api/collections/things"
	natsUsersPath = "/api/collections/nats_users/records/"
)

// ErrNeedPassword means the platform rejected the saved session and no
// password is configured. Setting the password for one start fixes it.
var ErrNeedPassword = errors.New("the platform session has lapsed and no platform password is set")

// ErrNoSession means Get was called before the first sync saved a session.
var ErrNoSession = errors.New("no platform session yet: the first sync has not finished")

type Keeper struct {
	cfg  Config
	log  *slog.Logger
	m    *Metrics
	http *http.Client

	syncMu sync.Mutex // one sync at a time: Run and Get may both start one

	mu       sync.Mutex // guards lastSync and lastErr
	lastSync time.Time  // last successful sync
	lastErr  error      // error of the last sync, nil if it succeeded
}

// New checks cfg, fills its defaults and returns a keeper. It refuses an
// http:// URL unless AllowInsecure is set, a creds file mode that grants other
// users access, and a session file that is the creds file. Defaults: the
// session file beside the creds file, mode 0600, a 5m sync interval.
func New(cfg Config, log *slog.Logger, m *Metrics) (*Keeper, error) {
	cfg, err := cfg.normalize()
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Keeper{cfg: cfg, log: log, m: m, http: &http.Client{Timeout: 15 * time.Second}}, nil
}

// retryAfterFailure is when a failed sync is tried again, if SyncInterval
// is longer. It lets a first start recover quickly from a short platform
// outage, without a mode of its own.
const retryAfterFailure = 30 * time.Second

// Run syncs at once, then after every SyncInterval, until ctx is done. A
// failed sync is tried again after 30 seconds.
func (k *Keeper) Run(ctx context.Context) {
	for {
		next := k.cfg.SyncInterval
		if err := k.Sync(ctx); err != nil && retryAfterFailure < next {
			next = retryAfterFailure
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
		}
	}
}

// waitPoll is how often WaitForCreds looks for the creds file.
const waitPoll = 250 * time.Millisecond

// WaitForCreds returns nil once the creds file exists, or ctx's error when ctx
// ends first. Call it between `go k.Run(ctx)` and the NATS connect: nats.go
// reads the creds file before it dials, so a connect on a first start, before
// the first sync, fails at once even with RetryOnFailedConnect. It replaces
// the readiness gate a sidecar's consumer waited on. A file left from an
// earlier run returns at once, so a restart during a platform outage still
// starts.
func (k *Keeper) WaitForCreds(ctx context.Context) error {
	t := time.NewTicker(waitPoll)
	defer t.Stop()
	for !fileExists(k.cfg.CredsFile) {
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the first creds file at %s: %w", k.cfg.CredsFile, ctx.Err())
		case <-t.C:
		}
	}
	return nil
}

// Sync runs one sync and records its result for readiness and metrics.
func (k *Keeper) Sync(ctx context.Context) error {
	k.syncMu.Lock()
	changed, err := k.sync(ctx)
	k.syncMu.Unlock()

	k.mu.Lock()
	k.lastErr = err
	if err == nil {
		k.lastSync = time.Now()
	}
	k.mu.Unlock()

	if err != nil {
		k.m.syncErrors.Inc()
		k.log.Warn("sync failed", "error", err)
		return err
	}
	k.m.lastSync.SetToCurrentTime()
	if changed {
		k.m.changes.Inc()
		k.log.Info("creds file written", "path", k.cfg.CredsFile)
	}
	return nil
}

func (k *Keeper) sync(ctx context.Context) (changed bool, err error) {
	prev := loadSession(k.cfg.SessionFile, k.log)

	token, natsUserID, err := k.authenticate(ctx, prev.Token)
	if err != nil {
		return false, err
	}
	if natsUserID == "" {
		return false, errors.New("the Thing has no NATS identity (nats_user) assigned")
	}

	var probe natsUser
	if err := k.get(ctx, token, natsUsersPath+natsUserID+"?fields=updated", &probe); err != nil {
		return false, fmt.Errorf("probe credential revision: %w", err)
	}

	next := session{Token: token, CredsRevision: probe.Updated}
	if probe.Updated != "" && probe.Updated == prev.CredsRevision && fileExists(k.cfg.CredsFile) {
		// Unchanged. Apply the creds file mode in case it was changed since
		// the file was written.
		if err := os.Chmod(k.cfg.CredsFile, k.cfg.CredsMode); err != nil {
			return false, err
		}
		return false, saveSession(k.cfg.SessionFile, next)
	}

	var user natsUser
	if err := k.get(ctx, token, natsUsersPath+natsUserID, &user); err != nil {
		return false, fmt.Errorf("read credential: %w", err)
	}

	var creds string
	if user.DeviceKey {
		var fresh *natsUser
		fresh, creds, err = k.deviceCreds(ctx, token, natsUserID, &user)
		if err != nil {
			return false, err
		}
		user = *fresh
	} else {
		if user.CredsFile == "" {
			return false, errors.New("the NATS identity has no credential; generate one on the platform")
		}
		creds = user.CredsFile
	}
	next.CredsRevision = user.Updated

	changed, err = writeIfChanged(k.cfg.CredsFile, []byte(creds), k.cfg.CredsMode)
	if err != nil {
		return false, err
	}
	return changed, saveSession(k.cfg.SessionFile, next)
}

// authenticate returns a fresh session token and the id of the Thing's NATS
// identity. It uses the password only when the platform rejects the saved
// token. When the platform can't be reached, it returns that error, so a
// platform outage is never reported as a lapsed session.
func (k *Keeper) authenticate(ctx context.Context, token string) (string, string, error) {
	if token != "" {
		t, id, err := k.auth(ctx, "/auth-refresh", token, nil)
		if err == nil {
			return t, id, nil
		}
		if !isRejected(err) {
			return "", "", fmt.Errorf("auth-refresh: %w", err)
		}
		k.log.Info("platform rejected the saved session", "error", err)
	}
	if k.cfg.Password == "" {
		return "", "", ErrNeedPassword
	}
	t, id, err := k.auth(ctx, "/auth-with-password", "",
		map[string]string{"identity": k.cfg.Identity, "password": k.cfg.Password})
	if err != nil {
		return "", "", fmt.Errorf("sign in as %s: %w", k.cfg.Identity, err)
	}
	return t, id, nil
}

// natsUser is the part of a nats_users record the keeper reads. CredsFile is
// set for a platform-held key; PublicKey and JWT for a device-held one.
type natsUser struct {
	CredsFile string `json:"creds_file"`
	Updated   string `json:"updated"`
	DeviceKey bool   `json:"device_key"`
	PublicKey string `json:"public_key"`
	JWT       string `json:"jwt"`
}

func (k *Keeper) auth(ctx context.Context, path, token string, body any) (string, string, error) {
	var resp struct {
		Token  string `json:"token"`
		Record struct {
			NATSUser string `json:"nats_user"`
		} `json:"record"`
	}
	if err := k.do(ctx, http.MethodPost, thingsPath+path, token, body, &resp); err != nil {
		return "", "", err
	}
	if resp.Token == "" {
		return "", "", errors.New("the platform returned no token")
	}
	return resp.Token, resp.Record.NATSUser, nil
}

func (k *Keeper) get(ctx context.Context, token, path string, out any) error {
	return k.do(ctx, http.MethodGet, path, token, nil, out)
}

// do sends one request. A nil out discards a success body.
func (k *Keeper) do(ctx context.Context, method, path, token string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(k.cfg.URL, "/")+path, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	resp, err := k.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// An error body is safe to show. A success body may hold the
		// private key, so it never goes into an error or a log.
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &httpError{status: resp.StatusCode, body: strings.TrimSpace(string(msg))}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type httpError struct {
	status int
	body   string
}

func (e *httpError) Error() string { return fmt.Sprintf("platform returned %d: %s", e.status, e.body) }

// isRejected reports whether the platform refused the token, as opposed to
// failing to answer.
func isRejected(err error) bool {
	var he *httpError
	return errors.As(err, &he) && (he.status == http.StatusUnauthorized || he.status == http.StatusForbidden)
}

// Get reads path on the platform as the keeper's Thing, with the session the
// keeper keeps, and decodes the JSON answer into out. An application calls it
// for a platform route of its own, such as GET /api/me/inventory, so it needs
// no second login and no password once the first sync is done (ADR 0010 in
// platform-docs).
//
// It returns ErrNoSession before the first sync has saved a session. When the
// platform answers 401, the saved token has lapsed: Get syncs once and tries
// again. Any other refusal, such as a 403 from a route the Thing may not call,
// is returned as it is, with the platform's message in the error.
func (k *Keeper) Get(ctx context.Context, path string, out any) error {
	token := loadSession(k.cfg.SessionFile, k.log).Token
	if token == "" {
		return ErrNoSession
	}
	err := k.get(ctx, token, path, out)
	var he *httpError
	if !errors.As(err, &he) || he.status != http.StatusUnauthorized {
		return err
	}
	if err := k.Sync(ctx); err != nil {
		return err
	}
	return k.get(ctx, loadSession(k.cfg.SessionFile, k.log).Token, path, out)
}

// RegisterChecks adds the readiness checks for /api/ready to reg.
func (k *Keeper) RegisterChecks(reg *health.Registry) {
	reg.Register("credentials", k.checkCredentials)
	reg.Register("platform", k.checkPlatform)
}

func (k *Keeper) checkCredentials(context.Context) health.Result {
	if fileExists(k.cfg.CredsFile) {
		return health.OK(k.cfg.CredsFile)
	}
	return health.Fail("no creds file yet at "+k.cfg.CredsFile,
		"See the platform check for why the first sync has not succeeded")
}

// checkPlatform never fails: the file on disk usually still works, and a
// platform outage must not take services out of rotation.
func (k *Keeper) checkPlatform(context.Context) health.Result {
	k.mu.Lock()
	last, lastErr := k.lastSync, k.lastErr
	k.mu.Unlock()

	switch {
	case errors.Is(lastErr, ErrNeedPassword):
		return health.Warn(lastErr.Error(),
			"Set the platform password for one start. If the Thing was deactivated and reactivated, an Owner or Admin sets a new password first.")
	case errors.Is(lastErr, ErrForeignKey):
		return health.Warn(lastErr.Error(),
			"An Owner or Admin revokes the NATS key on the Thing. The next sync then makes and enrolls a new one.")
	case lastErr != nil:
		return health.Warn("last sync failed: "+lastErr.Error(), "")
	case last.IsZero():
		return health.Warn("no sync has completed yet", "")
	case time.Since(last) > 3*k.cfg.SyncInterval:
		return health.Warn(fmt.Sprintf("last successful sync %s ago", time.Since(last).Round(time.Second)), "")
	default:
		return health.OK(fmt.Sprintf("last sync %s ago", time.Since(last).Round(time.Second)))
	}
}
