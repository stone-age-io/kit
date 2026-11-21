package subjects

import (
	"slices"
	"testing"
)

func TestFilter(t *testing.T) {
	cases := []struct {
		app     string
		scope   int
		channel string
		want    string
	}{
		{"acc", 1, Evt, "acc.*.evt.>"},
		{"kiosk", 1, Evt, "kiosk.*.evt.>"},
		{"helpdesk", 0, Cmd, "helpdesk.cmd.>"},
		{"helpdesk", 1, Evt, "helpdesk.*.evt.>"}, // at the hub, the org is the scope
	}
	for _, tc := range cases {
		if got := Filter(tc.app, tc.scope, tc.channel); got != tc.want {
			t.Errorf("Filter(%q, %d, %q) = %q, want %q", tc.app, tc.scope, tc.channel, got, tc.want)
		}
	}
}

func TestJoinRefusesUnsafeTokens(t *testing.T) {
	got, err := Join("acc", "hq", Evt, "door", "lobby-main", "tap")
	if err != nil || got != "acc.hq.evt.door.lobby-main.tap" {
		t.Fatalf("Join = %q, %v", got, err)
	}
	for _, bad := range []string{"", "a.b", "*", ">", "a b"} {
		if _, err := Join("acc", bad, Evt); err == nil {
			t.Errorf("Join accepted the token %q", bad)
		}
	}
	if _, err := Join(); err == nil {
		t.Error("Join accepted no tokens")
	}
}

func TestSplit(t *testing.T) {
	scope, channel, rest, ok := Split("acc.hq.evt.door.lobby-main.tap", "acc", 1)
	if !ok || !slices.Equal(scope, []string{"hq"}) || channel != Evt || !slices.Equal(rest, []string{"door", "lobby-main", "tap"}) {
		t.Fatalf("Split = %v %q %v %v", scope, channel, rest, ok)
	}
	if _, channel, rest, ok := Split("acc.hq.evt.fire", "acc", 1); !ok || channel != Evt || !slices.Equal(rest, []string{"fire"}) {
		t.Errorf("fire: %q %v %v", channel, rest, ok)
	}
	for _, s := range []string{"kiosk.K1.evt.x", "acc.hq.evt", "acc"} {
		if _, _, _, ok := Split(s, "acc", 1); ok {
			t.Errorf("Split(%q) should not match", s)
		}
	}
}

func TestOverlap(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"acc.*.evt.>", "acc.*.cmd.>", false},
		{"acc.*.evt.>", "acc.hq.evt.fire", true},
		{"acc.*.evt.>", "acc.*.*.*.evt.alarm", true}, // the old access control filter shape
		{"helpdesk.*.tickets.>", "helpdesk.*.events.>", false},
		{"a.>", "a", false}, // '>' needs at least one more token
		{"a.>", "a.b.c", true},
		{"a.*", "a.b.c", false},
		{"*.evt.>", "kiosk.K1.evt.x", false}, // a leading wildcard has a different shape here
		{"kiosk.*.evt.>", "acc.*.evt.>", false},
		{">", "anything.at.all", true},
	}
	for _, tc := range cases {
		if got := Overlap(tc.a, tc.b); got != tc.want {
			t.Errorf("Overlap(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
		if got := Overlap(tc.b, tc.a); got != tc.want {
			t.Errorf("Overlap(%q, %q) = %v, want %v (not symmetric)", tc.b, tc.a, got, tc.want)
		}
	}
}

// The channels themselves never overlap, which is the point of ADR 0008 rule 2.
func TestChannelFiltersAreDisjoint(t *testing.T) {
	var filters []string
	for _, ch := range []string{Evt, Cmd, Heartbeat, Telemetry} {
		filters = append(filters, Filter("app", 1, ch))
	}
	if err := Disjoint(filters...); err != nil {
		t.Fatal(err)
	}
	if err := Disjoint("acc.*.evt.>", "acc.hq.evt.fire"); err == nil {
		t.Fatal("Disjoint missed an overlap")
	}
}
