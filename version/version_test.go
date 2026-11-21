package version

import (
	"strings"
	"testing"
)

func TestSemver(t *testing.T) {
	cases := map[string]string{
		"v1.2.3":                             "1.2.3",
		"1.2.3":                              "1.2.3",
		"v0.1.0-rc.1":                        "0.1.0-rc.1",
		"v0.0.0-20261121120000-abcdef123456": "0.0.0-20261121120000-abcdef123456",
		"(devel)":                            DevSemver,
		"":                                   DevSemver,
		"v1.2":                               DevSemver,
	}
	for in, want := range cases {
		if got := Semver(in); got != want {
			t.Errorf("Semver(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildIsUsable(t *testing.T) {
	if Build() == "" {
		t.Fatal("Build must never be empty")
	}
}

func TestDependencyLinesAlignsTheVersionColumn(t *testing.T) {
	out := DependencyLines("example.com/a", "example.com/longer")
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %q", len(lines), out)
	}
	if strings.Index(lines[0], "unknown") != strings.Index(lines[1], "unknown") {
		t.Errorf("version column is not aligned:\n%s", out)
	}
}
