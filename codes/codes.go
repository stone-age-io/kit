// Package codes checks and compares the codes the platform issues. Ids are for
// storage and codes are for addressing (ADR 0002): a code is the same in the
// platform, in every application, in a subject and on a printed label.
//
// The patterns are copies of the platform's. Tests pin each one to the exact
// string, so a change shows up in review rather than as a code one side
// accepts and the other refuses.
package codes

import (
	"regexp"
	"strings"
)

// OrgPattern is an organization code: lowercase, globally unique and immutable.
// It matches OrgCodePattern in platform/hooks/org_code.go.
var OrgPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}$`)

// Pattern is a Thing or Location code, as the platform's schema validates
// `things.code` and `locations.code`. A code keeps the case it was entered in.
var Pattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)

// ValidOrg reports whether s is a well-formed organization code.
func ValidOrg(s string) bool { return OrgPattern.MatchString(s) }

// Valid reports whether s is a well-formed Thing or Location code. Every such
// code is also a safe NATS subject token.
func Valid(s string) bool { return Pattern.MatchString(s) }

// Equal compares two codes the way a person's lookup does: ignoring case. A
// scanner or a search box matches "door-1" to "DOOR-1" and then uses the stored
// spelling. Subjects, permissions and KV keys use the stored spelling exactly,
// so never use Equal on a machine path (ADR 0003 rule 3). Codes are ASCII, so
// simple case folding is enough.
func Equal(a, b string) bool { return strings.EqualFold(a, b) }
