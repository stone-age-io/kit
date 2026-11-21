package codes

import "testing"

// The platform is the authority on what a code may be. These strings must match
// platform/hooks/org_code.go and the `code` field pattern on `things` and
// `locations` in platform/schema.json. Change them only together.
func TestPatternsMatchThePlatform(t *testing.T) {
	if got, want := OrgPattern.String(), `^[a-z0-9][a-z0-9-]{1,30}$`; got != want {
		t.Errorf("OrgPattern = %s, want the platform's %s", got, want)
	}
	if got, want := Pattern.String(), `^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`; got != want {
		t.Errorf("Pattern = %s, want the platform's %s", got, want)
	}
}

func TestValid(t *testing.T) {
	for _, s := range []string{"816tech", "acme", "msp-west"} {
		if !ValidOrg(s) {
			t.Errorf("ValidOrg(%q) = false", s)
		}
	}
	for _, s := range []string{"", "a", "Acme", "-acme", "acme.west", "acme west"} {
		if ValidOrg(s) {
			t.Errorf("ValidOrg(%q) = true", s)
		}
	}
	for _, s := range []string{"DOOR-1", "CA-9KD-4PX", "rm_204", "x"} {
		if !Valid(s) {
			t.Errorf("Valid(%q) = false", s)
		}
	}
	// None of these is a safe subject token.
	for _, s := range []string{"", "-x", "a.b", "a*", "a>", "a b"} {
		if Valid(s) {
			t.Errorf("Valid(%q) = true", s)
		}
	}
}

func TestEqualIgnoresCase(t *testing.T) {
	if !Equal("door-1", "DOOR-1") {
		t.Error("a person's lookup must ignore case")
	}
	if Equal("DOOR-1", "DOOR-2") {
		t.Error("different codes compared equal")
	}
}
