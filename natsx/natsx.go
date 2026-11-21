// Package natsx connects an application to NATS the way every Stone-Age.io
// process should, registers it for service discovery, and publishes events in
// the shape ADR 0008 decided.
//
// It deliberately knows nothing about streams, consumers or KV buckets beyond
// that: the jetstream package already does those in one call each.
package natsx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/nats-io/nats.go"

	"github.com/stone-age-io/kit/health"
)

// Hooks are called on connection events, after they are logged. Any may be nil.
type Hooks struct {
	// Connected fires when a connection that started disconnected (see
	// Options.RetryOnFailedConnect) lands for the first time.
	Connected    func()
	Disconnected func()
	Reconnected  func()
	Closed       func()
}

// Options says how to connect.
type Options struct {
	// URLs are the servers to try. At least one is required.
	URLs []string
	// Creds is the path of a user creds file. nats.go reads it again on every
	// connect, so a file that creds-keeper rewrites after a Regenerate or a
	// Revoke is picked up at the next reconnect (ADR 0007 §4). Empty only in
	// tests, or when Extra carries another kind of auth.
	Creds string
	// Name is the client name a server reports in CONNZ. Use the program's
	// name; the Thing code goes in the service metadata (RegisterService).
	Name string
	// Log receives connection events. Nil discards them.
	Log *slog.Logger
	// Hooks are called on connection events.
	Hooks Hooks
	// RetryOnFailedConnect makes a first connect with no reachable server
	// non-fatal: Connect returns a connection that keeps trying in the
	// background. An edge box that must come up on cached state wants this. A
	// central process with nothing to do without NATS wants it false.
	RetryOnFailedConnect bool
	// Extra options are appended last: TLS, an NKey seed, a token.
	Extra []nats.Option
}

// Connect connects with the options every application needs:
//
//   - MaxReconnects(-1): reconnect forever. Giving up is never the right
//     answer for a long-running process.
//   - IgnoreAuthErrorAbort(): keep trying through auth errors. By default
//     nats.go stops after the same auth error twice, so after a Revoke the
//     client would never pick up the new creds file creds-keeper writes.
//   - Every connection event logged, and every async error logged with its
//     subject.
func Connect(o Options) (*nats.Conn, error) {
	if len(o.URLs) == 0 {
		return nil, errors.New("natsx: no NATS URL given")
	}
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	h := o.Hooks

	opts := []nats.Option{
		nats.Name(o.Name),
		nats.MaxReconnects(-1),
		nats.IgnoreAuthErrorAbort(),
		nats.DisconnectErrHandler(func(_ *nats.Conn, err error) {
			log.Warn("nats disconnected", "error", err)
			call(h.Disconnected)
		}),
		nats.ReconnectHandler(func(nc *nats.Conn) {
			log.Info("nats reconnected", "url", nc.ConnectedUrlRedacted())
			call(h.Reconnected)
		}),
		nats.ClosedHandler(func(nc *nats.Conn) {
			log.Warn("nats connection closed", "error", nc.LastError())
			call(h.Closed)
		}),
		nats.ErrorHandler(func(_ *nats.Conn, sub *nats.Subscription, err error) {
			subject := ""
			if sub != nil {
				subject = sub.Subject
			}
			log.Error("nats async error", "subject", subject, "error", err)
		}),
	}
	if o.RetryOnFailedConnect {
		opts = append(opts,
			nats.RetryOnFailedConnect(true),
			nats.ConnectHandler(func(nc *nats.Conn) {
				log.Info("nats connected", "url", nc.ConnectedUrlRedacted())
				call(h.Connected)
			}),
		)
	}
	if o.Creds != "" {
		opts = append(opts, nats.UserCredentials(o.Creds))
	}
	opts = append(opts, o.Extra...)

	nc, err := nats.Connect(strings.Join(o.URLs, ","), opts...)
	if err != nil {
		return nil, fmt.Errorf("natsx: connect to %v: %w", o.URLs, err)
	}
	if nc.IsConnected() {
		log.Info("nats connected", "url", nc.ConnectedUrlRedacted())
	} else {
		log.Warn("nats not reachable yet; retrying in the background", "urls", o.URLs)
	}
	return nc, nil
}

func call(fn func()) {
	if fn != nil {
		fn()
	}
}

// Ready is the readiness check for a NATS connection. It fails while the
// connection is down, since a process on the bus can do nothing without it. nc
// is a function so the check can be registered before the connection exists.
func Ready(nc func() *nats.Conn) health.Func {
	return func(context.Context) health.Result {
		c := nc()
		switch {
		case c == nil:
			return health.Fail("no NATS connection", "Check the NATS URL in the configuration.")
		case c.IsConnected():
			return health.OK("connected to " + c.ConnectedUrlRedacted())
		case c.IsClosed():
			return health.Fail("connection closed: "+errString(c.LastError()), "Restart the process. A closed connection does not come back.")
		default:
			return health.Fail("not connected ("+c.Status().String()+"): "+errString(c.LastError()),
				"Check that the server is reachable and the creds file is current. If creds-keeper runs beside this process, check its readiness too.")
		}
	}
}

func errString(err error) string {
	if err == nil {
		return "no error reported"
	}
	return err.Error()
}
