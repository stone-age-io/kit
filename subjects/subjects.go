// Package subjects is the grammar every application's NATS subjects follow
// (ADR 0008 rules 1 and 2):
//
//	{app}.{scope}.{channel}.{rest}         inside a tenant account
//	{app}.{org}.{scope}.{channel}.{rest}   at the hub, after a managed-org import
//
// The scope is a fixed number of code tokens for each application, so one
// filter captures a whole channel. At the hub the organization code is one more
// scope token: pass scopeTokens+1.
//
// It is the grammar only. An application's own subjects (a door's tap, a
// ticket's create) are its contract and stay in the application.
package subjects

import (
	"errors"
	"fmt"
	"strings"
)

// The channels, from ADR 0008 rule 2. An application may add a channel of its
// own for raw input, as long as no stream captures it.
const (
	// Evt is an event: something happened. Stored in the application's stream.
	Evt = "evt"
	// Cmd is a command or a request. Core NATS, never stored.
	Cmd = "cmd"
	// Heartbeat is liveness. Core NATS, never stored.
	Heartbeat = "heartbeat"
	// Telemetry is a measurement. Stored.
	Telemetry = "telemetry"
)

// ValidToken reports why s cannot be one subject token, or nil if it can. A
// token may not be empty, and may not contain '.', '*', '>' or whitespace.
func ValidToken(s string) error {
	if s == "" {
		return errors.New("empty subject token")
	}
	if i := strings.IndexAny(s, ".*> \t\r\n"); i >= 0 {
		return fmt.Errorf("subject token %q contains %q", s, s[i])
	}
	return nil
}

// Join builds a subject from tokens, refusing any token that is not safe. Use
// it wherever a token comes from data (a code, a verb from a payload), so a
// stray '.' or '*' cannot change which subject a message lands on.
func Join(tokens ...string) (string, error) {
	if len(tokens) == 0 {
		return "", errors.New("no subject tokens")
	}
	for _, t := range tokens {
		if err := ValidToken(t); err != nil {
			return "", err
		}
	}
	return strings.Join(tokens, "."), nil
}

// Filter is the one stream filter that captures a channel of an application:
// app, one '*' per scope token, the channel, then '>'. For example
// Filter("acc", 1, Evt) is "acc.*.evt.>".
func Filter(app string, scopeTokens int, channel string) string {
	parts := make([]string, 0, scopeTokens+3)
	parts = append(parts, app)
	for range scopeTokens {
		parts = append(parts, "*")
	}
	parts = append(parts, channel, ">")
	return strings.Join(parts, ".")
}

// Split takes a subject apart by the grammar. ok is false when the subject is
// not this application's, or is too short to have a scope, a channel and at
// least one more token.
func Split(subject, app string, scopeTokens int) (scope []string, channel string, rest []string, ok bool) {
	tokens := strings.Split(subject, ".")
	if len(tokens) < scopeTokens+3 || tokens[0] != app {
		return nil, "", nil, false
	}
	return tokens[1 : 1+scopeTokens], tokens[1+scopeTokens], tokens[2+scopeTokens:], true
}

// Overlap reports whether some subject could match both filters. JetStream
// refuses two streams whose subjects overlap, and a consumer whose filter
// overlaps another stream's can re-ingest what it emits.
func Overlap(a, b string) bool {
	return overlap(strings.Split(a, "."), strings.Split(b, "."))
}

func overlap(a, b []string) bool {
	switch {
	case len(a) == 0 && len(b) == 0:
		return true
	case len(a) > 0 && a[0] == ">":
		return len(b) > 0
	case len(b) > 0 && b[0] == ">":
		return len(a) > 0
	case len(a) == 0 || len(b) == 0:
		return false
	case a[0] == b[0] || a[0] == "*" || b[0] == "*":
		return overlap(a[1:], b[1:])
	default:
		return false
	}
}

// Disjoint returns an error naming the first pair of filters that overlap, or
// nil. Run it in a test over every stream filter an application declares.
func Disjoint(filters ...string) error {
	for i := range filters {
		for j := i + 1; j < len(filters); j++ {
			if Overlap(filters[i], filters[j]) {
				return fmt.Errorf("filters %q and %q overlap", filters[i], filters[j])
			}
		}
	}
	return nil
}
