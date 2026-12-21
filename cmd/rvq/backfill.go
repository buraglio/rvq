package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"rvq/internal/mrt"
	"rvq/internal/store"
)

func cmdBackfill(args []string, stdout, stderr io.Writer) int {
	var c common
	fs := newFlags("backfill", &c, stderr)
	asnS := fs.String("asn", "", "origin ASN (required)")
	sinceS := fs.String("since", "4mo", "window start: 4mo, 30d, 2w, 1y or a date")
	stepS := fs.String("step", "7d", "spacing between RIB dumps; each dump per collector is a large download")
	backend := fs.String("backend", "monocle", "MRT tool to shell out to (monocle)")
	dry := fs.Bool("dry-run", false, "print the commands that would run; run and store nothing")
	allCollectors := fs.Bool("all-collectors", false, "backfill all collectors")
	path := fs.String("store", store.DefaultPath(), "SQLite store path")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	asn, err := asnArg(*asnS)
	if err != nil || asn == 0 {
		fmt.Fprintln(stderr, "usage: rvq backfill --asn A --since 4mo --backend monocle (--collector C ... | --all-collectors) [--step 7d] [--dry-run]")
		return 2
	}
	if *backend != "monocle" {
		fmt.Fprintf(stderr, "unknown backend %q (available: monocle)\n", *backend)
		return 2
	}
	if !validateCollectorScope(c.collectors, *allCollectors, false, false, stderr) {
		return 2
	}
	now := time.Now().UTC()
	since, err := parseSince(*sinceS, now)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	step, err := parseStep(*stepS)
	if err != nil || step == 0 {
		fmt.Fprintln(stderr, "bad --step")
		return 2
	}
	b := mrt.Monocle{}
	ctx := context.Background()
	cols := c.collectors
	if *allCollectors {
		if cols, err = c.client().Collectors(ctx); err != nil {
			fmt.Fprintln(stderr, "error listing collectors (pass --collector to skip):", err)
			return 1
		}
	}
	if *dry {
		if err := b.Available(); err != nil {
			fmt.Fprintf(stderr, "warning: %v\n", err)
		}
		n, _ := mrt.BackfillDry(b, asn, cols, since, now, step, stdout)
		fmt.Fprintf(stderr, "dry-run: %d snapshot time(s) × %d collector(s); nothing run or stored\n", n, len(cols))
		return 0
	}
	if err := b.Available(); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	st, err := store.Open(*path)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	defer st.Close()
	n, err := mrt.Backfill(ctx, b, mrt.ExecRunner{}, st, asn, cols, since, now, step, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "error after %d snapshot(s): %v\n", n, err)
		return 1
	}
	fmt.Fprintf(stdout, "backfill: %d new snapshot(s) stored in %s\n", n, *path)
	return 0
}
