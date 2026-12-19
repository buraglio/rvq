package mrt

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rvq/internal/model"
	"rvq/internal/store"
)

var ctx = context.Background()

func fixture(t *testing.T) string {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "mrt_monocle.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseMonocle(t *testing.T) {
	recs, err := Monocle{}.Parse(strings.NewReader(fixture(t)))
	if err != nil || len(recs) != 4 {
		t.Fatalf("%d %v", len(recs), err)
	}
	r := recs[1]
	if r.Prefix != "1.0.0.0/24" || r.PeerASN != 7594 || r.PeerIP != "45.127.173.66" || r.OriginASN != 13335 ||
		model.PathString(r.ASPath) != "7594 13335" || len(r.Communities) != 4 || r.Source != "mrt" || r.Collector != "route-views.sydney" ||
		r.TS.Format(time.RFC3339) != "2026-11-10T14:46:14Z" {
		t.Fatalf("%+v", r)
	}
	if recs[3].OriginASN != 64500 || model.PathString(recs[3].ASPath) != "7594 64500 64501" {
		t.Fatalf("as-set: %+v", recs[3])
	}
}

func TestParseBadLineNamesLine(t *testing.T) {
	_, err := Monocle{}.Parse(strings.NewReader("{}\nnot json\n"))
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("%v", err)
	}
}

func TestCommandAndAvailability(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	got := strings.Join(Monocle{}.Command(13335, at, "route-views.sg"), " ")
	for _, want := range []string{"monocle search", "-P routeviews", "-c route-views.sg", "-D rib", "-o 13335", "-t 1796083200", "-T 1796090399", "--format json-line"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	err := Monocle{Bin: "definitely-not-installed-xyz"}.Available()
	if err == nil || !strings.Contains(err.Error(), "brew install monocle") {
		t.Fatalf("want install hint, got %v", err)
	}
}

type fakeRunner struct {
	files map[string]bool // collector → has a RIB file
	fail  bool
	calls [][]string
}

func (f *fakeRunner) Run(_ context.Context, argv []string, out io.Writer) error {
	f.calls = append(f.calls, argv)
	col := argv[indexOf(argv, "-c")+1]
	if indexOf(argv, "--broker-files") >= 0 {
		if f.files[col] {
			io.WriteString(out, "http://archive.routeviews.org/x/rib.bz2\n")
		}
		return nil
	}
	if f.fail {
		return errors.New("monocle exited 1")
	}
	io.WriteString(out, strings.ReplaceAll(fixtureText, "route-views.sydney", col))
	return nil
}

func indexOf(a []string, s string) int {
	for i, x := range a {
		if x == s {
			return i
		}
	}
	return -1
}

var fixtureText string

func newStore(t *testing.T) *store.Store {
	b, _ := os.ReadFile(filepath.Join("..", "..", "testdata", "mrt_monocle.jsonl"))
	fixtureText = string(b)
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestBackfillStoresSnapshotsIdempotently(t *testing.T) {
	st := newStore(t)
	r := &fakeRunner{files: map[string]bool{"c1": true, "c2": true}}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	n, err := Backfill(ctx, Monocle{}, r, st, 13335, []string{"c1", "c2"}, from, from.Add(48*time.Hour), 24*time.Hour, io.Discard)
	if err != nil || n != 3 { // day 1, 2, 3 inclusive
		t.Fatalf("n=%d %v", n, err)
	}
	snaps, _ := st.Snapshots(ctx, 13335)
	if len(snaps) != 3 || snaps[0].Source != "mrt" || len(snaps[0].Collectors) != 2 {
		t.Fatalf("%+v", snaps)
	}
	recs, _ := st.Load(ctx, snaps[0].ID)
	if len(recs) != 6 { // 3 origin-13335 records × 2 collectors (the as-set line has another origin)
		t.Fatalf("%d", len(recs))
	}
	if n, err = Backfill(ctx, Monocle{}, r, st, 13335, []string{"c1", "c2"}, from, from.Add(48*time.Hour), 24*time.Hour, io.Discard); err != nil || n != 0 {
		t.Fatalf("rerun should add nothing: n=%d %v", n, err)
	}
}

func TestMissingRIBFileExcludedFromCoverage(t *testing.T) {
	st := newStore(t)
	r := &fakeRunner{files: map[string]bool{"c1": true}} // c2 has no RIB at that time
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if _, err := Backfill(ctx, Monocle{}, r, st, 13335, []string{"c1", "c2"}, from, from, 24*time.Hour, io.Discard); err != nil {
		t.Fatal(err)
	}
	snaps, _ := st.Snapshots(ctx, 13335)
	if len(snaps) != 1 || len(snaps[0].Collectors) != 1 || snaps[0].Collectors[0] != "c1" {
		t.Fatalf("%+v", snaps)
	}
}

func TestNonzeroExitWritesNothing(t *testing.T) {
	st := newStore(t)
	r := &fakeRunner{files: map[string]bool{"c1": true}, fail: true}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if _, err := Backfill(ctx, Monocle{}, r, st, 13335, []string{"c1"}, from, from, time.Hour, io.Discard); err == nil {
		t.Fatal("want error")
	}
	if l, _ := st.Snapshots(ctx, 13335); len(l) != 0 {
		t.Fatalf("partial snapshot: %+v", l)
	}
}

func TestDryRunPrintsCommandsRunsNothing(t *testing.T) {
	st := newStore(t)
	r := &fakeRunner{files: map[string]bool{"c1": true}}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var out strings.Builder
	n, err := BackfillDry(Monocle{}, 13335, []string{"c1"}, from, from.Add(24*time.Hour), 24*time.Hour, &out)
	if err != nil || n != 2 || strings.Count(out.String(), "monocle search") != 2 || len(r.calls) != 0 {
		t.Fatalf("n=%d %v\n%s", n, err, out.String())
	}
	if l, _ := st.Snapshots(ctx, 13335); len(l) != 0 {
		t.Fatal("dry-run stored data")
	}
}
