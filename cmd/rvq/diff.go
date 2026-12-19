package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"rvq/internal/diff"
	"rvq/internal/model"
	"rvq/internal/store"
)

// parseSince accepts Nd, Nw, Nmo, Ny (relative to now) or an RFC 3339 / YYYY-MM-DD date.
func parseSince(s string, now time.Time) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	for _, u := range []struct {
		suffix string
		add    func(time.Time, int) time.Time
	}{
		{"mo", func(t time.Time, n int) time.Time { return t.AddDate(0, -n, 0) }},
		{"y", func(t time.Time, n int) time.Time { return t.AddDate(-n, 0, 0) }},
		{"w", func(t time.Time, n int) time.Time { return t.AddDate(0, 0, -7*n) }},
		{"d", func(t time.Time, n int) time.Time { return t.AddDate(0, 0, -n) }},
	} {
		if strings.HasSuffix(s, u.suffix) {
			if n, err := strconv.Atoi(strings.TrimSuffix(s, u.suffix)); err == nil && n > 0 {
				return u.add(now, n), nil
			}
		}
	}
	return time.Time{}, fmt.Errorf("bad --since %q (want e.g. 4mo, 30d, 2w, 1y or 2026-09-01)", s)
}

func parseStep(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	if strings.HasSuffix(s, "d") {
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "d")); err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("bad --step %q (want e.g. 1d, 12h)", s)
	}
	return d, nil
}

// pairs groups snapshots by source (api and mrt are never compared with each other), drops those
// before since, thins to at least step apart, and returns consecutive pairs.
func pairs(snaps []store.Snap, since time.Time, step time.Duration) [][2]store.Snap {
	bySrc := map[string][]store.Snap{}
	var order []string
	for _, s := range snaps {
		if s.TS.Before(since) {
			continue
		}
		l := bySrc[s.Source]
		if len(l) > 0 && step > 0 && s.TS.Sub(l[len(l)-1].TS) < step {
			continue
		}
		if len(l) == 0 {
			order = append(order, s.Source)
		}
		bySrc[s.Source] = append(l, s)
	}
	var out [][2]store.Snap
	for _, src := range order {
		l := bySrc[src]
		for i := 1; i < len(l); i++ {
			out = append(out, [2]store.Snap{l[i-1], l[i]})
		}
	}
	return out
}

func filterCols(rs []model.Record, cols multi) []model.Record {
	if len(cols) == 0 {
		return rs
	}
	var out []model.Record
	for _, r := range rs {
		for _, c := range cols {
			if r.Collector == c {
				out = append(out, r)
				break
			}
		}
	}
	return out
}

func cmdDiff(args []string, stdout, stderr io.Writer) int {
	var c common
	fs := newFlags("diff", &c, stderr)
	asnS := fs.String("asn", "", "origin ASN (required)")
	sinceS := fs.String("since", "4mo", "window start: 4mo, 30d, 2w, 1y or a date")
	stepS := fs.String("step", "", "minimum spacing between compared snapshots, e.g. 1d")
	path := fs.String("store", store.DefaultPath(), "SQLite store path")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	asn, err := asnArg(*asnS)
	if err != nil || asn == 0 {
		fmt.Fprintln(stderr, "usage: rvq diff --asn A [--since 4mo] [--collector C ...] [--step 1d] [--store PATH]")
		return 2
	}
	since, err := parseSince(*sinceS, time.Now().UTC())
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	step, err := parseStep(*stepS)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	st, err := store.Open(*path)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	defer st.Close()
	ctx := context.Background()
	snaps, err := st.Snapshots(ctx, asn)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	ev := []diff.Event{}
	for _, p := range pairs(snaps, since, step) {
		a, err := st.Load(ctx, p[0].ID)
		if err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		b, err := st.Load(ctx, p[1].ID)
		if err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		covA, covB := p[0].Collectors, p[1].Collectors
		if len(c.collectors) > 0 {
			covA, covB = intersect(covA, c.collectors), intersect(covB, c.collectors)
		}
		for _, e := range diff.Compare(filterCols(a, c.collectors), filterCols(b, c.collectors), covA, covB) {
			e.TS = p[1].TS
			ev = append(ev, e)
		}
	}
	if len(snaps) < 2 {
		fmt.Fprintf(stderr, "note: %d snapshot(s) stored for AS%d; need at least 2 (run `rvq snapshot` on a schedule, or `rvq backfill`)\n", len(snaps), asn)
	}
	return emit(&c, stdout, stderr, ev, nil)
}

func intersect(have []string, want multi) []string {
	var out []string
	for _, h := range have {
		for _, w := range want {
			if h == w {
				out = append(out, h)
			}
		}
	}
	return out
}
