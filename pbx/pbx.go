// Package pbx holds the small pieces every application that embeds PocketBase
// repeats: auth defaults, readiness checks, the readiness and metrics routes,
// the embedded console and the operator's branding overlay.
//
// It is its own Go module so that a program with no PocketBase (a service)
// never gets PocketBase in its go.mod. It also pins the one PocketBase version
// the applications run: bumping PocketBase is one kit release and one bump per
// application.
//
// Always import PocketBase from ganigeorgiev.com/pocketbase. The GitHub module
// is archived, and Go treats it as an unrelated module whose core.App does not
// match this one.
package pbx

import "ganigeorgiev.com/pocketbase/pocketbase/core"

// EnforceEmailVisibility sets emailVisibility on every new record in the named
// auth collections. PocketBase defaults it to false, which hides the email from
// everyone but the record's owner and breaks staff lists and assignee pickers.
// It acts on create only, so give existing rows a backfill migration. Call it
// once, at boot.
func EnforceEmailVisibility(app core.App, collections ...string) {
	if len(collections) == 0 {
		return
	}
	app.OnRecordCreate(collections...).BindFunc(func(e *core.RecordEvent) error {
		e.Record.SetEmailVisibility(true)
		return e.Next()
	})
}
