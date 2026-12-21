# rvq: RouteViews query CLI

Query [api.routeviews.org](https://api.routeviews.org/docs/) from the command line, keep snapshots, and see how an ASN's announcements changed over time. Pure Go, no cgo, one binary.

Install with Homebrew (macOS and Linux):

```
brew install buraglio/rvq/rvq
```

Or build from source:

```
make build            # ./rvq
make cross            # dist/ for linux, darwin, windows, freebsd
```

## What it can and can't do

- The **RouteViews API only serves the current RIB** (RIB dumps every 2h). It has no per-prefix history.
- So history comes from two places, both stored in one local SQLite file (default `~/.cache/rvq/rvq.db`, override with `--store`):
  1. `rvq snapshot` — your own history from today onward, taken from the API (fast, light).
  2. `rvq backfill` — the past, taken from RouteViews' MRT archive by running an external tool (`monocle`; slow, large downloads).
- `rvq diff` compares consecutive snapshots. **API and MRT snapshots are never compared with each other** (different time resolution and fields).

## Live queries

Work with no key and no store. Guests get 1 request/s; with a key, 10/s (`--api-key KEY` or `RVQ_API_KEY`).

| Command | Example |
|---|---|
| `asn <ASN> [--af 4\|6]` | `rvq asn 13335 --af 4` — prefixes originated by the ASN |
| `prefix <prefix> [--strict]` | `rvq prefix 1.1.1.0/24 --strict --collector route-views.sg` — one row per reporting peer, with RPKI state |
| `peers [--af --asn --collector]` | `rvq peers --collector route-views.sg --asn 2497` |
| `collectors` | `rvq collectors` |
| `adjacent <ASN> [--af --collector]` | `rvq adjacent 13335` |
| `peer-routes <collector> <peerASN> <peerIP>` | `rvq peer-routes route-views.sg 2497 27.111.228.196 --regex '_13335$' --community 13335: --limit 50` |
| `rpki --prefix P \| --asn A` | `rvq rpki --prefix 1.1.1.0/24` |

`--collector` repeats. `--limit` on `peer-routes` caps total rows. Output: `--format table|json|ndjson|csv` (default: table on a terminal, ndjson when piped). An empty result is not an error.

For `rpki --prefix`, if the aggregate RPKI endpoint has no result, rvq checks the exact prefix in the live collector view. The `source` field identifies `rpki` or `prefix`; the live prefix response does not provide a validation timestamp, so its timestamp is empty. Neither view establishes RPKI status for an unobserved route.

## Watching an ASN over time

```
# 1. take snapshots on a schedule (cron / launchd / systemd timer)
rvq snapshot --asn 13335 --collector route-views.sg --collector route-views.sydney

# 2. what changed, per collector and peer, in the last 4 months
rvq diff --asn 13335 --since 4mo --collector route-views.sg --collector route-views.sydney --step 1d --format csv
```

`snapshot` requires `--collector`, `--peer-asn`, or an explicit `--all-collectors`. It queries every matching peer and stores only routes whose origin is the ASN. `--peer-asn` alone searches that peer ASN across all collectors. A full sweep can reach ~1,400 peers and may require more requests due to pagination and retries; use an API key and be considerate of this public resource. `--all-collectors` cannot be combined with `--collector`, but can be combined with `--peer-asn`.

Use the same peer scope for snapshots you intend to compare: coverage is tracked per collector, so changing `--peer-asn` can produce false announcements or withdrawals.

Event types: `announce`, `withdraw`, `path-change`, `origin-change`, `community-change`, and `gap`. A `gap` means a collector was covered in only one of the two snapshots, so changes there can't be told from missing data and are **not** reported as withdrawals/announcements.

`--since` takes `4mo`, `30d`, `2w`, `1y` or a date (`2026-09-01`). Snapshots before it are ignored, and the first one inside the window is the baseline. `--step 1d` skips snapshots closer than that.

## Backfilling history from the MRT archive

```
brew install monocle                       # or: cargo install monocle
rvq backfill --asn 13335 --since 4mo --step 7d --collector route-views.sg --dry-run   # show what would run
rvq backfill --asn 13335 --since 4mo --step 7d --collector route-views.sg
rvq diff --asn 13335 --since 4mo
```

What it does, per RIB dump time and collector:

1. runs `monocle search … --broker-files` to check that a dump exists (if not, that collector is left out of the snapshot's coverage, so `diff` shows a `gap`);
2. runs `monocle search -P routeviews -c <collector> -D rib -o <ASN> -t <T> -T <T+7199> --format json-line …`, which downloads the dump from archive.routeviews.org, filters by origin ASN and prints JSON lines;
3. normalizes the lines and stores one snapshot (`source=mrt`) for that time, all collectors together, in one transaction.

Backfill requires at least one `--collector` or an explicit `--all-collectors`. `--dry-run` prints those commands and runs nothing. Re-running is safe: times already stored are skipped. If `monocle` fails, nothing is stored for that time and the error is shown.

Cost: each dump per collector is a large download and ~30s of CPU (route-views.sydney: ~33s). 4 months at `--step 1d` across several collectors is hours. The default `--step 7d` is a compromise. Dumps exist every 2h; times are aligned to those.

Only `monocle` is supported today; the `Backend` interface in `internal/mrt` is where another (e.g. bgpkit) would go.

## API quirks handled

- Guests are redirected (302) to `/guest/...`; followed automatically.
- RPKI state spelled `not-found` in `/prefix` and `notfound` in `/rpki`; normalized to `not-found`.
- `/asn/{ASN}` returns prefixes only, so paths/peers come from `/rib/prefixes-from-peer` with an origin regex.
- 429/5xx are retried with backoff.

## Develop

```
make test
```

## License

[LICENSE](LICENSE.md)

## AI-Assisted Development Notice

This software contains components generated by Large Language Model (LLM) or machine intelligence platforms. AI tools were used to assist in various stages of the development lifecycle. A human reviewed all AI-generated content. Code generated by LLMs may occasionally contain subtle logical errors or inefficiencies that were not detected during review.
