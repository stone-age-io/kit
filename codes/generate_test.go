package codes

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

func free(string) (bool, error) { return false, nil }

func TestNewShape(t *testing.T) {
	// Written out, not built from the constants, so a changed alphabet fails.
	bare := regexp.MustCompile(`^[3-9A-HJ-NP-Y]{3}-[3-9A-HJ-NP-Y]{3}$`)
	seen := map[rune]bool{}
	codes := map[string]bool{}
	repeats := 0
	for range 2000 {
		code, err := New("", free)
		if err != nil {
			t.Fatal(err)
		}
		if !bare.MatchString(code) || !Valid(code) {
			t.Fatalf("code = %q, want XXX-XXX from the alphabet", code)
		}
		if codes[code] {
			repeats++
		}
		codes[code] = true
		for _, c := range strings.Split(code, "-") {
			if !strings.ContainsAny(c, "ABCDEFGHJKLMNPQRSTUVWXY") || !strings.ContainsAny(c, "3456789") {
				t.Fatalf("code = %q: every chunk needs a letter and a digit", code)
			}
		}
		for _, r := range strings.ReplaceAll(code, "-", "") {
			seen[r] = true
		}
	}
	if len(seen) != 30 {
		t.Errorf("2000 codes used %d symbols, want all 30", len(seen))
	}

	// One repeat in 2000 honest draws happens about 1% of the time, so it is not
	// a failure. A constant or a short cycle repeats hundreds of times.
	if repeats > 2 {
		t.Errorf("%d repeats in 2000 codes", repeats)
	}

	for _, prefix := range []string{"C", "CA", "BLDG"} {
		code, err := New(prefix, free)
		if err != nil {
			t.Fatal(err)
		}
		rest, ok := strings.CutPrefix(code, prefix+"-")
		if !ok || !bare.MatchString(rest) || !Valid(code) {
			t.Errorf("code = %q, want %s-XXX-XXX", code, prefix)
		}
	}
}

func TestNewTriesAgainWhenTaken(t *testing.T) {
	var tried []string
	code, err := New("", func(c string) (bool, error) {
		tried = append(tried, c)
		return len(tried) < 3, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tried) != 3 || code != tried[2] {
		t.Errorf("tried %v and returned %q, want the third", tried, code)
	}
}

func TestNewGivesUp(t *testing.T) {
	calls := 0
	code, err := New("CA", func(string) (bool, error) { calls++; return true, nil })
	if err == nil || code != "" {
		t.Errorf("New = %q, %v; want an error when every code is taken", code, err)
	}
	if calls != attempts {
		t.Errorf("taken ran %d times, want %d", calls, attempts)
	}

	broken := errors.New("database is locked")
	if code, err := New("", func(string) (bool, error) { return false, broken }); !errors.Is(err, broken) || code != "" {
		t.Errorf("New = %q, %v; want the error from taken and no code", code, err)
	}
}
