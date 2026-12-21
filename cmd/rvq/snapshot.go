package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"rvq/internal/api"
	"rvq/internal/model"
	"rvq/internal/store"
)

// takeSnapshot records every route whose origin is asn, per collector peer, then stores it atomically.
// The /asn endpoint only lists prefixes, so paths come from /rib/prefixes-from-peer with an origin regex.
func takeSnapshot(ctx context.Context, cl *api.Client, st *store.Store, asn uint32, collectors []string, peerASN uint32, progress io.Writer) (store.Snap, int, error) {
	if len(collectors) == 0 {
		var err error
		if collectors, err = cl.Collectors(ctx); err != nil {
			return store.Snap{}, 0, err
		}
	}
	var recs []model.Record
	queried := 0
	for _, col := range collectors {
		peers, err := cl.Peers(ctx, "", peerASN, col)
		if err != nil {
			return store.Snap{}, 0, err
		}
		for i, p := range peers {
			if p.PrefixCount == 0 {
				continue
			}
			fmt.Fprintf(progress, "\r%s: peer %d/%d", col, i+1, len(peers))
			rs, err := cl.PeerRoutes(ctx, col, p.ASN, p.Addr, api.PeerRouteFilter{Regex: "_" + strconv.FormatUint(uint64(asn), 10) + "$"})
			if err != nil {
				return store.Snap{}, 0, fmt.Errorf("%s peer %s: %w", col, p.Addr, err)
			}
			queried++
			for _, r := range rs {
				if r.OriginASN == asn {
					recs = append(recs, r)
				}
			}
		}
		fmt.Fprintln(progress)
	}
	now := time.Now().UTC()
	sn := store.Snap{ID: fmt.Sprintf("api-%d-%d", asn, now.UnixNano()), ASN: asn, TS: now, Source: "api", Collectors: collectors}
	return sn, queried, st.Insert(ctx, sn, recs)
}

func cmdSnapshot(args []string, stdout, stderr io.Writer) int {
	var c common
	fs := newFlags("snapshot", &c, stderr)
	asnS := fs.String("asn", "", "origin ASN (required)")
	peerASN := fs.Uint("peer-asn", 0, "only peers with this ASN")
	allCollectors := fs.Bool("all-collectors", false, "query all collectors")
	path := fs.String("store", store.DefaultPath(), "SQLite store path")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	asn, err := asnArg(*asnS)
	if err != nil || asn == 0 {
		fmt.Fprintln(stderr, "usage: rvq snapshot --asn A [--collector C ... | --all-collectors] [--peer-asn N] [--store PATH]")
		return 2
	}
	if *peerASN > uint(^uint32(0)) {
		fmt.Fprintln(stderr, "error: invalid --peer-asn")
		return 2
	}
	if !validateCollectorScope(c.collectors, *allCollectors, *peerASN != 0, true, stderr) {
		return 2
	}
	st, err := store.Open(*path)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	defer st.Close()
	sn, n, err := takeSnapshot(context.Background(), c.client(), st, asn, c.collectors, uint32(*peerASN), stderr)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	fmt.Fprintf(stdout, "snapshot %s: %d peers queried, stored in %s\n", sn.ID, n, *path)
	return 0
}
