package pbx

import (
	"context"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/stone-age-io/kit/health"
)

// Database fails when the database does not answer a trivial query.
func Database(app core.App) health.Func {
	return func(ctx context.Context) health.Result {
		var n int
		if err := app.DB().NewQuery("SELECT 1").WithContext(ctx).Row(&n); err != nil {
			return health.Fail("not responding: "+err.Error(),
				"Check that pb_data is writable and that no other process holds it.")
		}
		return health.OK("responding")
	}
}

// Schema fails when any of the named collections is missing. That is a binary
// whose migrations never ran: PocketBase's own collections exist, the app
// serves, and none of its own data is there. Name the collections the app
// cannot work without.
func Schema(app core.App, collections ...string) health.Func {
	return func(context.Context) health.Result {
		for _, name := range collections {
			if _, err := app.FindCollectionByNameOrId(name); err != nil {
				return health.Fail("collection "+name+" is missing",
					"Run the binary's `migrate up` command, or start it with `serve`, which applies migrations first.")
			}
		}
		return health.OK(fmt.Sprintf("%d collections present", len(collections)))
	}
}

// SchemaVersion fails when the database is AHEAD of the binary: it has applied
// migrations this binary does not know. Migrations do not roll back, so an
// older binary on newer pb_data runs against columns and rules it does not
// understand. Nothing can be pending while a probe runs, because `serve`
// applies every migration before it listens.
func SchemaVersion(app core.App) health.Func {
	return func(ctx context.Context) health.Result {
		known := map[string]bool{}
		for _, list := range []core.MigrationsList{core.SystemMigrations, core.AppMigrations} {
			for _, m := range list.Items() {
				known[m.File] = true
			}
		}
		var applied []string
		if err := app.DB().NewQuery("SELECT file FROM {{_migrations}}").WithContext(ctx).Column(&applied); err != nil {
			return health.Skip("could not read the migrations table: " + err.Error())
		}
		var unknown []string
		for _, f := range applied {
			if !known[f] {
				unknown = append(unknown, f)
			}
		}
		if len(unknown) > 0 {
			return health.Fail(
				fmt.Sprintf("the database has %d migration(s) this binary does not know, starting with %s", len(unknown), unknown[0]),
				"This pb_data was written by a newer version. Run that version instead; migrations do not roll back.")
		}
		return health.OK(fmt.Sprintf("%d applied, none unknown", len(applied)))
	}
}

// ServeReady registers GET /api/ready, serving the prober's latest report.
// Register it from OnServe.
func ServeReady(se *core.ServeEvent, p *health.Prober) {
	se.Router.GET("/api/ready", func(re *core.RequestEvent) error {
		health.WriteJSON(re.Response, p.Snapshot())
		return nil
	})
}

// ServeMetrics registers GET /metrics, serving g. An empty token leaves it
// open; otherwise the token is required as Bearer or as a Basic password.
// Register it from OnServe.
func ServeMetrics(se *core.ServeEvent, g prometheus.Gatherer, token string) {
	h := health.MetricsHandler(g, token)
	se.Router.GET("/metrics", func(re *core.RequestEvent) error {
		h.ServeHTTP(re.Response, re.Request)
		return nil
	})
}
