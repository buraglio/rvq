// Package mrt backfills history by shelling out to an external MRT search tool and normalizing its output.
package mrt

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"rvq/internal/model"
	"rvq/internal/store"
)

// RIBInterval is how often RouteViews writes a RIB dump (00:00, 02:00, ... UTC).
const RIBInterval = 2 * time.Hour

type Backend interface {
	Name() string
	Available() error // nil, or an error carrying install instructions
	// Command is the argv that prints every route originated by asn in the RIB dump taken at `at`.
	Command(asn uint32, at time.Time, collector string) []string
	// FilesCommand prints the archive URL(s) of that dump; empty output means no dump exists.
	FilesCommand(asn uint32, at time.Time, collector string) []string
	Parse(r io.Reader) ([]model.Record, error)
}

type Runner interface {
	Run(ctx context.Context, argv []string, stdout io.Writer) error
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, argv []string, stdout io.Writer) error {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	var errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}
		return fmt.Errorf("%s: %w: %s", argv[0], err, msg)
	}
	return nil
}

// Monocle drives https://github.com/bgpkit/monocle (`monocle search`).
type Monocle struct{ Bin string }

func (m Monocle) bin() string {
	if m.Bin == "" {
		return "monocle"
	}
	return m.Bin
}

func (Monocle) Name() string { return "monocle" }

func (m Monocle) Available() error {
	if _, err := exec.LookPath(m.bin()); err != nil {
		return fmt.Errorf("%s not found on PATH.\n  install: brew install monocle   (or: cargo install monocle)\n  docs:    https://github.com/bgpkit/monocle", m.bin())
	}
	return nil
}

func (m Monocle) base(asn uint32, at time.Time, collector string) []string {
	t := at.Unix()
	return []string{m.bin(), "search", "-P", "routeviews", "-c", collector, "-D", "rib",
		"-o", strconv.FormatUint(uint64(asn), 10),
		"-t", strconv.FormatInt(t, 10), "-T", strconv.FormatInt(t+int64(RIBInterval/time.Second)-1, 10)} // window matches exactly one dump
}

func (m Monocle) Command(asn uint32, at time.Time, collector string) []string {
	return append(m.base(asn, at, collector), "--format", "json-line", "--time-format", "rfc3339",
		"--fields", "collector,timestamp,peer_ip,peer_asn,prefix,as_path,origin_asns,communities")
}

func (m Monocle) FilesCommand(asn uint32, at time.Time, collector string) []string {
	return append(m.base(asn, at, collector), "--broker-files")
}

func (Monocle) Parse(r io.Reader) ([]model.Record, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	var out []model.Record
	for line := 1; sc.Scan(); line++ {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var j struct {
			ASPath      string    `json:"as_path"`
			Collector   string    `json:"collector"`
			Communities []string  `json:"communities"`
			Origins     []string  `json:"origin_asns"`
			PeerASN     uint32    `json:"peer_asn"`
			PeerIP      string    `json:"peer_ip"`
			Prefix      string    `json:"prefix"`
			TS          time.Time `json:"timestamp"`
		}
		if err := json.Unmarshal(sc.Bytes(), &j); err != nil {
			return nil, fmt.Errorf("monocle output line %d: %w", line, err)
		}
		path := model.ParsePath(j.ASPath)
		var origin uint32
		if len(j.Origins) > 0 {
			n, _ := strconv.ParseUint(j.Origins[0], 10, 32)
			origin = uint32(n)
		} else if len(path) > 0 {
			origin = path[len(path)-1]
		}
		out = append(out, model.Record{TS: j.TS, Source: "mrt", Collector: j.Collector, PeerASN: j.PeerASN, PeerIP: j.PeerIP,
			Prefix: j.Prefix, OriginASN: origin, ASPath: path, Communities: j.Communities})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// times lists RIB dump times from..to (inclusive), step apart, aligned to RIBInterval.
func times(from, to time.Time, step time.Duration) []time.Time {
	var out []time.Time
	for at := from.UTC().Truncate(RIBInterval); !at.After(to); {
		out = append(out, at)
		next := at.Add(step).Truncate(RIBInterval)
		if !next.After(at) {
			next = at.Add(RIBInterval)
		}
		at = next
	}
	return out
}

// BackfillDry prints the data command it would run for each (time, collector); it runs nothing.
func BackfillDry(b Backend, asn uint32, collectors []string, from, to time.Time, step time.Duration, w io.Writer) (int, error) {
	ts := times(from, to, step)
	for _, at := range ts {
		for _, c := range collectors {
			fmt.Fprintln(w, strings.Join(b.Command(asn, at, c), " "))
		}
	}
	return len(ts), nil
}

func fetch(ctx context.Context, b Backend, r Runner, argv []string) ([]model.Record, error) {
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(r.Run(ctx, argv, pw)) }()
	recs, err := b.Parse(pr)
	pr.CloseWithError(io.ErrClosedPipe) // unblock the runner if Parse stopped early
	return recs, err
}

// Backfill stores one snapshot per RIB time (source "mrt"), skipping ones already stored.
// A collector with no dump at a time is left out of that snapshot's coverage so diff reports a gap, not withdrawals.
// Each snapshot is written atomically only after every collector for that time succeeded.
func Backfill(ctx context.Context, b Backend, r Runner, st *store.Store, asn uint32, collectors []string, from, to time.Time, step time.Duration, progress io.Writer) (int, error) {
	existing, err := st.Snapshots(ctx, asn)
	if err != nil {
		return 0, err
	}
	have := map[string]bool{}
	for _, s := range existing {
		have[s.ID] = true
	}
	added := 0
	for _, at := range times(from, to, step) {
		id := fmt.Sprintf("mrt-%d-%d", asn, at.Unix())
		if have[id] {
			continue
		}
		var recs []model.Record
		var covered []string
		for _, c := range collectors {
			fmt.Fprintf(progress, "%s %s ", at.Format("2006-01-02T15:04Z"), c)
			var files bytes.Buffer
			if err := r.Run(ctx, b.FilesCommand(asn, at, c), &files); err != nil {
				return added, err
			}
			if strings.TrimSpace(files.String()) == "" {
				fmt.Fprintln(progress, "no RIB dump, skipped")
				continue
			}
			rs, err := fetch(ctx, b, r, b.Command(asn, at, c))
			if err != nil {
				return added, fmt.Errorf("%s at %s: %w", c, at.Format(time.RFC3339), err)
			}
			fmt.Fprintf(progress, "%d routes\n", len(rs))
			for _, x := range rs {
				if x.OriginASN == asn {
					recs = append(recs, x)
				}
			}
			covered = append(covered, c)
		}
		if err := st.Insert(ctx, store.Snap{ID: id, ASN: asn, TS: at, Source: "mrt", Collectors: covered}, recs); err != nil {
			return added, err
		}
		added++
	}
	return added, nil
}
