package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"rvq/internal/api"
	"rvq/internal/out"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

func validateCollectorScope(collectors []string, all, peerScoped, allowPeer bool, stderr io.Writer) bool {
	for _, collector := range collectors {
		if strings.TrimSpace(collector) == "" {
			fmt.Fprintln(stderr, "error: --collector cannot be empty")
			return false
		}
	}
	if all && len(collectors) > 0 {
		fmt.Fprintln(stderr, "error: --all-collectors cannot be combined with --collector")
		return false
	}
	if len(collectors) == 0 && !all && !peerScoped {
		if allowPeer {
			fmt.Fprintln(stderr, "error: select --collector, --peer-asn, or --all-collectors")
		} else {
			fmt.Fprintln(stderr, "error: select --collector or --all-collectors")
		}
		return false
	}
	return true
}

// common holds flags shared by every command.
type common struct {
	format, key string
	collectors  multi
}

func newFlags(name string, c *common, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&c.format, "format", "", "table|json|ndjson|csv (default: table on a TTY, else ndjson)")
	fs.StringVar(&c.key, "api-key", os.Getenv("RVQ_API_KEY"), "RouteViews API key (or RVQ_API_KEY)")
	fs.Var(&c.collectors, "collector", "collector name (repeatable)")
	return fs
}

// parse allows flags after positionals (stdlib flag stops at the first positional).
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func (c *common) client() *api.Client {
	base := os.Getenv("RVQ_BASE_URL")
	if base == "" {
		base = api.DefaultBase
	}
	return api.New(c.key, base)
}

func emit(c *common, stdout, stderr io.Writer, rows any, err error) int {
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	f := c.format
	if f == "" {
		if sf, ok := stdout.(*os.File); ok {
			f = out.DefaultFormat(sf)
		} else {
			f = "ndjson"
		}
	}
	if err := out.Write(stdout, f, rows); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 2
	}
	return 0
}

func asnArg(s string) (uint32, error) {
	n, err := strconv.ParseUint(strings.TrimPrefix(strings.ToUpper(s), "AS"), 10, 32)
	return uint32(n), err
}

func need(stderr io.Writer, pos []string, n int, use string) bool {
	if len(pos) != n {
		fmt.Fprintf(stderr, "usage: rvq %s\n", use)
		return false
	}
	return true
}

func cmdASN(args []string, stdout, stderr io.Writer) int {
	var c common
	fs := newFlags("asn", &c, stderr)
	af := fs.String("af", "", "4 or 6")
	pos, err := parse(fs, args)
	if err != nil || !need(stderr, pos, 1, "asn <ASN> [--af 4|6]") {
		return 2
	}
	asn, err := asnArg(pos[0])
	if err != nil {
		fmt.Fprintf(stderr, "bad ASN %q\n", pos[0])
		return 2
	}
	p, err := c.client().ASN(context.Background(), asn, *af)
	return emit(&c, stdout, stderr, nonNil(p), err)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func cmdPrefix(args []string, stdout, stderr io.Writer) int {
	var c common
	fs := newFlags("prefix", &c, stderr)
	strict := fs.Bool("strict", false, "exact match only")
	pos, err := parse(fs, args)
	if err != nil || !need(stderr, pos, 1, "prefix <prefix> [--strict]") {
		return 2
	}
	recs, err := c.client().Prefix(context.Background(), pos[0], *strict)
	if len(c.collectors) > 0 {
		keep := recs[:0]
		for _, r := range recs {
			for _, cn := range c.collectors {
				if r.Collector == cn {
					keep = append(keep, r)
					break
				}
			}
		}
		recs = keep
	}
	return emit(&c, stdout, stderr, nonNil(recs), err)
}

func cmdPeers(args []string, stdout, stderr io.Writer) int {
	var c common
	fs := newFlags("peers", &c, stderr)
	af := fs.String("af", "", "4 or 6")
	asn := fs.Uint("asn", 0, "peer ASN")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	cl, cols := c.client(), c.collectors
	if len(cols) == 0 {
		cols = multi{""}
	}
	var all []api.Peer
	for _, col := range cols {
		p, err := cl.Peers(context.Background(), *af, uint32(*asn), col)
		if err != nil {
			return emit(&c, stdout, stderr, nil, err)
		}
		all = append(all, p...)
	}
	return emit(&c, stdout, stderr, nonNil(all), nil)
}

func cmdCollectors(args []string, stdout, stderr io.Writer) int {
	var c common
	if _, err := parse(newFlags("collectors", &c, stderr), args); err != nil {
		return 2
	}
	cs, err := c.client().Collectors(context.Background())
	return emit(&c, stdout, stderr, nonNil(cs), err)
}

func cmdAdjacent(args []string, stdout, stderr io.Writer) int {
	var c common
	fs := newFlags("adjacent", &c, stderr)
	af := fs.String("af", "", "4 or 6")
	pos, err := parse(fs, args)
	if err != nil || !need(stderr, pos, 1, "adjacent <ASN> [--af --collector]") {
		return 2
	}
	asn, err := asnArg(pos[0])
	if err != nil {
		fmt.Fprintf(stderr, "bad ASN %q\n", pos[0])
		return 2
	}
	cols := c.collectors
	if len(cols) == 0 {
		cols = multi{""}
	}
	var all []api.Peer
	for _, col := range cols {
		p, err := c.client().Adjacent(context.Background(), asn, *af, col)
		if err != nil {
			return emit(&c, stdout, stderr, nil, err)
		}
		all = append(all, p...)
	}
	return emit(&c, stdout, stderr, nonNil(all), nil)
}

func cmdPeerRoutes(args []string, stdout, stderr io.Writer) int {
	var c common
	fs := newFlags("peer-routes", &c, stderr)
	regex := fs.String("regex", "", "Cisco-style AS-path regex, e.g. _13335$")
	limit := fs.Int("limit", 0, "max records to return (0 = all)")
	var comms multi
	fs.Var(&comms, "community", "community substring (repeatable, AND)")
	pos, err := parse(fs, args)
	if err != nil || !need(stderr, pos, 3, "peer-routes <collector> <peerASN> <peerIP> [--regex --community --limit]") {
		return 2
	}
	pasn, err := asnArg(pos[1])
	if err != nil {
		fmt.Fprintf(stderr, "bad peer ASN %q\n", pos[1])
		return 2
	}
	recs, err := c.client().PeerRoutes(context.Background(), pos[0], pasn, pos[2], api.PeerRouteFilter{Regex: *regex, Communities: comms, Limit: *limit})
	return emit(&c, stdout, stderr, nonNil(recs), err)
}

func cmdRPKI(args []string, stdout, stderr io.Writer) int {
	var c common
	fs := newFlags("rpki", &c, stderr)
	pfx := fs.String("prefix", "", "prefix")
	asnS := fs.String("asn", "", "origin ASN")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	var st []api.RPKIState
	var err error
	switch {
	case *pfx != "":
		st, err = c.client().RPKIPrefix(context.Background(), *pfx)
	case *asnS != "":
		n, e := asnArg(*asnS)
		if e != nil {
			fmt.Fprintf(stderr, "bad ASN %q\n", *asnS)
			return 2
		}
		st, err = c.client().RPKIASN(context.Background(), n)
	default:
		fmt.Fprintln(stderr, "usage: rvq rpki (--prefix P | --asn A)")
		return 2
	}
	if err == nil && len(st) == 0 && *pfx != "" {
		fmt.Fprintln(stderr, "no RPKI state found in RouteViews aggregate or live prefix data")
	}
	return emit(&c, stdout, stderr, nonNil(st), err)
}
