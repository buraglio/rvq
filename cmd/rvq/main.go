// rvq queries api.routeviews.org, snapshots results and diffs them over time.
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `usage: rvq <command> [args] [flags]

live queries:
  asn <ASN> [--af 4|6]                      prefixes originated by an ASN
  prefix <prefix> [--strict]                RIB lookup incl. RPKI and reporting peers
  peers [--af --asn --collector]            peers and prefix counts
  collectors                                collectors with RIB data
  adjacent <ASN> [--af --collector]         peers learning prefixes directly from ASN
  peer-routes <collector> <peerASN> <peerIP> [--regex --community --limit]
  rpki (--prefix P | --asn A)               RPKI validation state

history:
  snapshot --asn A [--collector C ... | --all-collectors] [--peer-asn N] [--store PATH]
  diff --asn A [--since 4mo] [--collector C ...] [--step 1d] [--store PATH]
  backfill --asn A (--collector C ... | --all-collectors) [--since 4mo] [--dry-run]

common flags: --format table|json|ndjson|csv   --api-key KEY (or RVQ_API_KEY)
`

// version is set at release time via -ldflags.
var version = "dev"

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintln(stdout, "rvq", version)
		return 0
	}
	cmds := map[string]func([]string, io.Writer, io.Writer) int{
		"asn": cmdASN, "prefix": cmdPrefix, "peers": cmdPeers, "collectors": cmdCollectors,
		"adjacent": cmdAdjacent, "peer-routes": cmdPeerRoutes, "rpki": cmdRPKI, "snapshot": cmdSnapshot, "diff": cmdDiff, "backfill": cmdBackfill,
	}
	if f, ok := cmds[args[0]]; ok {
		return f(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "unknown command %q\n%s", args[0], usage)
	return 2
}
