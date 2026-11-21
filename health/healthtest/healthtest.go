// Package healthtest checks that a readiness handler speaks the GET /api/ready
// wire format every Stone-Age.io process shares (platform-docs: Health &
// Metrics §2).
//
// It imports only the standard library, so a process that keeps its own health
// engine (the platform, the Agent) can run it in a test without taking the rest
// of the kit. That is how two copies of an engine stay on one format: a test on
// each side, not a library between them.
package healthtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var states = map[string]int{"skipped": 0, "ok": 1, "warn": 2, "fail": 3}

// Conform sends GET /api/ready to h and fails t if the response breaks the wire
// format. It checks whatever state the handler is in, so call it once for each
// state worth covering: before the first probe, ready, ready with a warning,
// and failing.
func Conform(t testing.TB, h http.Handler) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ready", nil))
	if err := Check(rec.Code, rec.Header(), rec.Body.Bytes()); err != nil {
		t.Errorf("GET /api/ready does not conform: %v\nbody: %s", err, rec.Body.String())
	}
}

// Check validates one readiness response. It returns the first problem found.
func Check(status int, header http.Header, body []byte) error {
	if ct := header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return fmt.Errorf("Content-Type is %q, want application/json", ct)
	}
	if cc := header.Get("Cache-Control"); cc != "no-store" {
		return fmt.Errorf("Cache-Control is %q, want no-store: a cached readiness answer is worse than none", cc)
	}
	if status != http.StatusOK && status != http.StatusServiceUnavailable {
		return fmt.Errorf("status is %d, want 200 or 503", status)
	}

	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return fmt.Errorf("body is not a JSON object: %w", err)
	}

	ready, ok := raw["ready"].(bool)
	if !ok {
		return fmt.Errorf("ready is missing or not a boolean")
	}
	if want := statusFor(ready); status != want {
		return fmt.Errorf("status is %d with ready=%v, want %d: only a failed check makes a process unready", status, ready, want)
	}
	state, ok := raw["state"].(string)
	if _, known := states[state]; !ok || !known {
		return fmt.Errorf("state is %v, want one of ok, warn, fail, skipped", raw["state"])
	}
	checks, ok := raw["checks"].([]any)
	if !ok {
		return fmt.Errorf("checks is missing or not an array")
	}

	// Before the first probe there is no report yet: unready, no checks, and a
	// detail saying why.
	if _, hasVersion := raw["version"]; !hasVersion {
		if ready || len(checks) != 0 {
			return fmt.Errorf("a body with no version must be the not-yet-probed answer: ready false and no checks")
		}
		if d, _ := raw["detail"].(string); d == "" {
			return fmt.Errorf("the not-yet-probed answer must say why in detail")
		}
		return nil
	}

	for _, field := range []string{"version", "uptime", "took"} {
		if _, ok := raw[field].(string); !ok {
			return fmt.Errorf("%s is missing or not a string", field)
		}
	}
	checked, _ := raw["checked"].(string)
	if _, err := time.Parse(time.RFC3339Nano, checked); err != nil {
		return fmt.Errorf("checked is %v, want an RFC 3339 time", raw["checked"])
	}

	worst, anyFail := -1, false
	for i, c := range checks {
		obj, ok := c.(map[string]any)
		if !ok {
			return fmt.Errorf("checks[%d] is not an object", i)
		}
		name, _ := obj["name"].(string)
		if name == "" {
			return fmt.Errorf("checks[%d] has no name", i)
		}
		cs, _ := obj["state"].(string)
		sev, known := states[cs]
		if !known {
			return fmt.Errorf("check %q has state %v, want one of ok, warn, fail, skipped", name, obj["state"])
		}
		for _, field := range []string{"detail", "fix", "took"} {
			if v, present := obj[field]; present {
				if _, ok := v.(string); !ok {
					return fmt.Errorf("check %q: %s is not a string", name, field)
				}
			}
		}
		if i > 0 {
			if prev, _ := checks[i-1].(map[string]any)["name"].(string); prev > name {
				return fmt.Errorf("checks are not sorted by name: %q before %q", prev, name)
			}
		}
		if sev > worst {
			worst = sev
		}
		if cs == "fail" {
			anyFail = true
		}
	}
	if ready == anyFail {
		return fmt.Errorf("ready=%v, but a failed check is present=%v: ready must be false exactly when a check failed", ready, anyFail)
	}
	if len(checks) > 0 && states[state] != worst {
		return fmt.Errorf("state is %q, want the worst check state", state)
	}
	return nil
}

func statusFor(ready bool) int {
	if ready {
		return http.StatusOK
	}
	return http.StatusServiceUnavailable
}
