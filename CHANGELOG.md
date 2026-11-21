# Changelog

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
