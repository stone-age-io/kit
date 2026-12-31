# kit

Shared Go packages for the applications built on the
[Stone-Age.io](https://stone-age.io) platform: the helpdesk, access control,
the kiosk and the services. Each package implements something every one of them
must do the same way, so it is written once.

What an application does to fit the platform is described in
[Building an Application on the Platform](https://github.com/stone-age-io/platform-docs/blob/main/docs/building-an-app.md),
and the decisions behind it in
[ADR 0008](https://github.com/stone-age-io/platform-docs/blob/main/docs/decisions/0008-application-namespace.md).
This repository is the code for the parts of that page that would otherwise be
copied.

## Stability

The kit stays before 1.0, and a minor version can change its Go API. Its users
are the applications above, which are before 1.0 too. Pin a version if you
build on it.

## Packages

### `github.com/stone-age-io/kit`

| Package | What it does |
|---|---|
| [`health`](health) | The readiness engine behind `GET /api/ready`: named checks, `ok`/`warn`/`fail`/`skipped`, a cached prober, and `GET /metrics` with an optional token. Lifted from the platform. |
| [`health/healthtest`](health/healthtest) | `Conform(t, handler)` checks a readiness handler against the shared wire format. Standard library only, so the platform and the Agent can run it against their own engines. |
| [`natsx`](natsx) | `Connect` with the options a long-running process needs (reconnect forever, keep going through auth errors so a rewritten creds file is picked up after a Revoke), `RegisterService` with the Thing code in `metadata.code`, `PublishEvent` with `Nats-Msg-Id` and a checked `ts`, `Sized` for accounts that refuse a stream without a maximum size, and a readiness check. |
| [`subjects`](subjects) | The subject grammar `{app}.{scope}.{channel}.{rest}`: the four channels, a safe `Join`, one `Filter` per channel, `Split`, and `Disjoint` for a test over every stream filter. |
| [`credskeeper`](credskeeper) | Keeps one Thing's NATS creds file current from the platform: sign in once, renew the session, download only on a change, and enroll a device-held key when the identity has one. An application runs it in its own process ([ADR 0009](https://github.com/stone-age-io/platform-docs/blob/main/docs/decisions/0009-thing-credentials-in-kit.md)); the [creds-keeper](https://github.com/stone-age-io/services/blob/main/docs/creds-keeper.md) binary runs it for programs that cannot link Go. |
| [`codes`](codes) | The platform's organization and Thing/Location code patterns, pinned by tests, `New` to generate a code for a Thing, a Location or a person, and `Equal` for a person's case-insensitive lookup. |
| [`version`](version) | The build version from the toolchain's build info, its semver form for NATS service discovery, and any dependency's version. |

### `github.com/stone-age-io/kit/pbx`

A separate module, so a program without PocketBase never gets it in its
`go.mod`. It also sets the lowest PocketBase version an application can use.

| Function | What it does |
|---|---|
| `Database`, `Schema`, `SchemaVersion` | Readiness checks: the database answers, the app's collections exist, and the database is not ahead of the binary. |
| `ServeReady`, `ServeMetrics` | `GET /api/ready` and `GET /metrics` as PocketBase routes. |
| `ServeSPA` | The embedded console, with `index.html` for client-side routes, and never under `/api/` or `/_/`. |
| `Branding` | The operator's `/branding/*` overlay, with empty defaults for `theme.css` and `branding.json`. |
| `EnforceEmailVisibility` | Makes new staff emails visible, which PocketBase hides by default. |

## What is not here, on purpose

- **The Agent's Nebula and leaf node code.** `credskeeper` keeps a NATS creds
  file and nothing else. Only the Agent runs Nebula or a leaf node, so that
  code stays in the Agent ([ADR 0009](https://github.com/stone-age-io/platform-docs/blob/main/docs/decisions/0009-thing-credentials-in-kit.md) §5).
- **Wrappers over JetStream.** Creating a stream or binding a bucket is one
  call in `nats.go/jetstream`. A wrapper would add a layer and nothing else.
  `natsx.Sized` is not one: it decides the size, and the application still
  makes the call.
- **An application's own subjects, config loader or lifecycle.** The kit has no
  `kit.Run()`. Each package is a few functions an application calls from its
  own `main`.
- **Read models and KV snapshots.** Two applications do each today, in
  different shapes. A package will follow when a third does it the same way.

A package belongs here when at least three programs would otherwise carry a copy
of it, and it implements a contract they must agree on.

## Versions

The kit is before 1.0. Each application pins a version, and a minor release can
change an API: the [CHANGELOG](CHANGELOG.md) says how. The two modules are
tagged separately, as `v0.x.y` and `pbx/v0.x.y`.

Always import PocketBase from `ganigeorgiev.com/pocketbase`. The GitHub module
is archived, and Go treats it as a different module.

## Develop

```sh
go test ./...                 # the root module
cd pbx && go test ./...       # pbx, against the root module version in pbx/go.mod
```

To change both modules together, create an untracked `go.work`:

```sh
go work init . ./pbx
```

MIT. See [LICENSE](LICENSE).
