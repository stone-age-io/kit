package credskeeper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"

	natsjwt "github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"
)

// DEVICE-HELD KEYS
//
// A NATS identity made with device_key holds its own key pair: the platform
// has only the public half and signs a JWT for it, and never stores a seed or
// a creds_file (platform feature 15c). So the keeper makes the pair, keeps
// the seed beside the creds file (0600), and enrolls the public half with
// POST /api/me/keys. The mode comes from the identity record, not from
// configuration. Ported from the Agent's internal/platform/devicekeys.go,
// with its rules.
//
// One rule decides everything: IF THE PLATFORM HAS NO KEY FOR ME, MAKE A NEW
// ONE. Never send again a key the platform dropped. An empty public_key means
// the identity has not enrolled yet, or an owner or admin revoked the key;
// either way the old key, if there is one, is not coming back.
//
//	platform public_key   the keeper
//	empty                 makes a pair, writes the seed, then enrolls it
//	the same as mine      builds the creds file
//	something else        stops: this host did not make that key
//
// Write first, then enroll. A crash in between leaves a seed nobody enrolled,
// and the next sync finds the platform empty and makes another.

// keysPath is the platform's enrollment route. Thing auth, no record id: the
// target is the caller's own nats_user.
const keysPath = "/api/me/keys"

// ErrForeignKey means the platform holds a public key this host does not
// hold the seed for. An owner or admin pasted it, or the seed was lost. The
// keeper stops rather than make a new key over it: the platform would refuse
// a second key, and the enrolled one is the one it trusts.
var ErrForeignKey = errors.New("the platform has a NATS key enrolled for this Thing that this host does not hold")

// deviceCreds returns the creds file content for a device-held identity, and
// the identity as it stands afterwards (its `updated` moves when a key is
// enrolled).
func (k *Keeper) deviceCreds(ctx context.Context, token, natsUserID string, user *natsUser) (*natsUser, string, error) {
	if user.PublicKey == "" {
		if err := k.enrollNATSKey(ctx, token); err != nil {
			return nil, "", err
		}
		var fresh natsUser
		if err := k.get(ctx, token, natsUsersPath+natsUserID, &fresh); err != nil {
			return nil, "", fmt.Errorf("read credential after enrolling: %w", err)
		}
		user = &fresh
	}

	path := k.cfg.seedFile()
	seed, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", fmt.Errorf("%w: there is no seed at %s", ErrForeignKey, path)
	}
	if err != nil {
		return nil, "", fmt.Errorf("read the NATS seed: %w", err)
	}
	seed = bytes.TrimSpace(seed)
	kp, err := nkeys.FromSeed(seed)
	if err != nil {
		return nil, "", fmt.Errorf("the NATS seed at %s does not parse: %w", path, err)
	}
	pub, err := kp.PublicKey()
	if err != nil {
		return nil, "", fmt.Errorf("derive the public key from %s: %w", path, err)
	}
	if pub != user.PublicKey {
		return nil, "", fmt.Errorf("%w: the seed at %s is for %s", ErrForeignKey, path, pub)
	}
	if user.JWT == "" {
		return nil, "", errors.New("the NATS key is enrolled but the platform has issued no JWT for it (is the identity deactivated?)")
	}

	creds, err := natsjwt.FormatUserConfig(user.JWT, seed)
	if err != nil {
		return nil, "", fmt.Errorf("build the creds file from the platform JWT and the local seed: %w", err)
	}
	return user, string(creds), nil
}

// enrollNATSKey makes a new user key pair, writes the seed, and enrolls the
// public key. Called only when the platform has no key, so it always makes a
// new one: an old seed on disk belongs to a key the platform dropped.
func (k *Keeper) enrollNATSKey(ctx context.Context, token string) error {
	kp, err := nkeys.CreateUser()
	if err != nil {
		return fmt.Errorf("generate a NATS key: %w", err)
	}
	seed, err := kp.Seed()
	if err != nil {
		return fmt.Errorf("read the new NATS seed: %w", err)
	}
	pub, err := kp.PublicKey()
	if err != nil {
		return fmt.Errorf("read the new NATS public key: %w", err)
	}
	if err := writeAtomic(k.cfg.seedFile(), seed, 0o600); err != nil {
		return fmt.Errorf("write the NATS seed: %w", err)
	}

	err = k.do(ctx, http.MethodPost, keysPath, token, map[string]string{"nats_public_key": pub}, nil)
	var he *httpError
	if errors.As(err, &he) && he.status == http.StatusConflict {
		// Someone enrolled a different key between our read and this call.
		return fmt.Errorf("%w: another key was enrolled while this host enrolled %s", ErrForeignKey, pub)
	}
	if err != nil {
		return fmt.Errorf("enroll the device key: %w", err)
	}
	k.log.Info("enrolled a device-held NATS key", "public_key", pub, "seed", k.cfg.seedFile())
	return nil
}
