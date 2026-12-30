# Changelog

## v0.5.0 — 2026-12-29

- `codes`: `New(prefix, taken)` generates a code such as `CA-9KD-4PX`, or
  `9KD-4PX` with no prefix, and tries again while `taken` says that the
  application already has it. Moved from the platform, so access control and the
  kiosk can give a person a code the same way (ADR 0013 in platform-docs).

## v0.4.0 — 2026-12-27

- `natsx`: `Sized` creates or updates a stream or bucket, and gives it a maximum
  size only when the account refuses one without, as Synadia Cloud does. A
  stream that already has a size keeps it.

## v0.3.0 — 2026-12-18

- `credskeeper`: `Keeper.Get(ctx, path, out)` reads a platform route as the
  keeper's Thing, with the session the keeper keeps, so an application needs
  no second login for a route of its own. The history service reads
  `GET /api/me/inventory` with it (ADR 0010 in platform-docs). It returns
  `ErrNoSession` before the first sync. On a 401 it syncs once and tries
  again; any other refusal comes back with the platform's message. `Sync` now
  runs one at a time, since `Run` and `Get` may both start one.

## v0.2.0 — 2026-11-22

- `credskeeper`: moved from `github.com/stone-age-io/services/credskeeper`
  with its tests, as ADR 0009 in platform-docs decides. The lifecycle is
  unchanged. API changes from the services package:
  - `New` returns `(*Keeper, error)`. It checks the `Config` and fills its
    defaults, so an application that fills `Config` from its own configuration
    is refused what `ConfigFromEnv` refuses.
  - `Config.AllowInsecure` replaces reading `PLATFORM_ALLOW_INSECURE` inside
    the package. `ConfigFromEnv` still reads it.
  - `WaitForCreds(ctx)` returns once the creds file exists. Call it before the
    NATS connect, which fails at once on a missing file.
  - A NATS identity made with `device_key` is served: the keeper makes the key
    pair, writes the seed beside the creds file as `.nk`, enrolls the public
    key with `POST /api/me/keys`, and builds the creds file from the
    platform's JWT. `ErrForeignKey` means the platform holds a key this host
    did not make, and the `platform` readiness check says how to fix it.

## v0.1.0 and pbx/v0.1.0 — 2026-11-21

The first version, phase 2 of the kit plan (`platform/plans/app-kit.md`).

- `health`: the readiness engine, lifted from the platform's `internal/health`,
  with `MetricsHandler` and `TokenMatches` for `GET /metrics`.
- `health/healthtest`: `Conform` and `Check` for the `GET /api/ready` wire
  format.
- `natsx`: `Connect`, `Ready`, `RegisterService` and `PublishEvent`.
- `subjects`: the ADR 0008 grammar.
- `codes`: the platform's code patterns.
- `version`: `Build`, `Semver`, `Dependency` and `DependencyLines`.
- `pbx` (its own module): `Database`, `Schema`, `SchemaVersion`, `ServeReady`,
  `ServeMetrics`, `ServeSPA`, `Branding` and `EnforceEmailVisibility`, on
  PocketBase v0.41.1.
