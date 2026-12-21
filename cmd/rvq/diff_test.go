package main

import (
	"strings"
	"testing"
	"time"

	"rvq/internal/store"
)

func TestParseSince(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Time{
		"4mo":        time.Date(2026, 8, 19, 12, 0, 0, 0, time.UTC),
		"10d":        time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC),
		"1y":         time.Date(2025, 12, 19, 12, 0, 0, 0, time.UTC),
		"2w":         time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		"2026-09-01": time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
	} {
		got, err := parseSince(in, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("%s: %v %v want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "mo", "4x", "abc"} {
		if _, err := parseSince(bad, now); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func TestParseStep(t *testing.T) {
	if d, err := parseStep("1d"); err != nil || d != 24*time.Hour {
		t.Fatal(d, err)
	}
	if d, err := parseStep("6h"); err != nil || d != 6*time.Hour {
		t.Fatal(d, err)
	}
}

func TestPairsNeverMixSources(t *testing.T) {
	d := func(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }
	snaps := []store.Snap{
		{ID: "a1", TS: d(1), Source: "api"}, {ID: "m1", TS: d(2), Source: "mrt"},
		{ID: "a2", TS: d(3), Source: "api"}, {ID: "m2", TS: d(4), Source: "mrt"},
		{ID: "old", TS: d(1).AddDate(-1, 0, 0), Source: "api"},
	}
	p := pairs(snaps, d(1), 0)
	if len(p) != 2 || p[0][0].ID != "a1" || p[0][1].ID != "a2" || p[1][0].ID != "m1" || p[1][1].ID != "m2" {
		t.Fatalf("%+v", p)
	}
}

func TestPairsStepThins(t *testing.T) {
	var snaps []store.Snap
	for h := 0; h < 49; h += 12 { // every 12h over 2 days
		snaps = append(snaps, store.Snap{ID: string(rune('a' + h/12)), TS: time.Date(2026, 12, 1, h, 0, 0, 0, time.UTC).Add(0), Source: "api"})
	}
	p := pairs(snaps, time.Time{}, 24*time.Hour)
	if len(p) != 2 { // kept: h0, h24, h48
		t.Fatalf("%d pairs", len(p))
	}
}

func TestBackfillArgs(t *testing.T) {
	if c, _, _ := do("backfill"); c != 2 {
		t.Fatal("asn required")
	}
	if c, _, e := do("backfill", "--asn", "1", "--backend", "bgpkit"); c != 2 || !strings.Contains(e, "unknown backend") {
		t.Fatalf("%d %s", c, e)
	}
	c, out, _ := do("backfill", "--asn", "13335", "--collector", "route-views.sg", "--since", "2026-12-01", "--step", "7d", "--dry-run")
	if c != 0 || !strings.Contains(out, "monocle search") || !strings.Contains(out, "-c route-views.sg") {
		t.Fatalf("%d %q", c, out)
	}
}

func TestBackfillScope(t *testing.T) {
	fixtureServer(t, map[string]string{"/rib/collectors": "rib_collectors.json"})
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"missing", nil, 2},
		{"empty collector", []string{"--collector", ""}, 2},
		{"conflicting collectors", []string{"--collector", "route-views.sg", "--all-collectors"}, 2},
		{"collector", []string{"--collector", "route-views.sg"}, 0},
		{"all", []string{"--all-collectors"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"backfill", "--asn", "13335", "--since", "1d", "--dry-run"}, tc.args...)
			if code, _, stderr := do(args...); code != tc.want {
				t.Fatalf("code=%d stderr=%s", code, stderr)
			}
		})
	}
}
