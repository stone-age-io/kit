// Package version answers "what build is this": a string for a person, a strict
// semver string for NATS service discovery, and the version of any dependency.
// Everything comes from the build info the Go toolchain records, so an ordinary
// `go build` needs no flags.
package version

import (
	"fmt"
	"regexp"
	"runtime/debug"
	"strings"
)

// Dev is what an untagged build reports, and DevSemver what Semver falls back to.
const (
	Dev       = "(devel)"
	DevSemver = "0.0.0-dev"
)

// stamped is set at link time by a release build that has no VCS information
// to read, such as a container build whose context leaves out .git:
//
//	-ldflags "-X github.com/stone-age-io/kit/version.stamped=v0.1.0"
//
// It is empty for an ordinary `go build`, which stamps the module version from
// the checkout on its own.
var stamped string

// Build is the version this binary reports: the link-time stamp when a release
// set one, otherwise the main module's version as `go build` recorded it (a
// tag, a pseudo-version between tags, or "(devel)").
func Build() string {
	if stamped != "" {
		return stamped
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return Dev
}

// semverPattern is the regular expression semver.org publishes, which is also
// the one NATS micro validates a service version against.
var semverPattern = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)

// Semver renders a version in the form NATS micro accepts: the leading "v" is
// dropped, and anything still not semver ("(devel)", most often) reports as
// 0.0.0-dev rather than refusing to register. Losing discovery because a
// developer build has no tag would be the wrong trade.
func Semver(v string) string {
	v = strings.TrimPrefix(v, "v")
	if semverPattern.MatchString(v) {
		return v
	}
	return DevSemver
}

// Dependency returns the module version of the given module path as recorded in
// the build info, or "unknown". A library has no link-time stamp of its own, so
// this is the only record of which PocketBase or NATS client a binary carries.
func Dependency(path string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, dep := range info.Deps {
		if dep.Path == path {
			if dep.Replace != nil && dep.Replace.Version != "" {
				return dep.Replace.Version
			}
			return dep.Version
		}
	}
	return "unknown"
}

// DependencyLines renders one indented "name version" line per module path,
// for a multi-line `--version` string. Names are the last path segment, and the
// version column is aligned.
func DependencyLines(paths ...string) string {
	width := 0
	for _, p := range paths {
		if n := len(shortName(p)); n > width {
			width = n
		}
	}
	var b strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, shortName(p), Dependency(p))
	}
	return b.String()
}

// shortName is the last segment of a module path: the name a human uses.
func shortName(path string) string {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}
