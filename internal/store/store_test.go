package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"rvq/internal/model"
)

var ctx = context.Background()

func open(t *testing.T) *Store {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func rec(prefix string, path ...uint32) model.Record {
	return model.Record{TS: time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC), Source: "api", Collector: "route-views.sg", PeerASN: 2497,
		PeerIP: "27.111.228.196", Prefix: prefix, OriginASN: 13335, ASPath: path, Communities: []string{"2:1", "1:1"}}
}

func TestRoundTrip(t *testing.T) {
	s := open(t)
	snap := Snap{ID: "s1", ASN: 13335, TS: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), Source: "api", Collectors: []string{"route-views.sg", "linx"}}
	in := []model.Record{rec("1.1.1.0/24", 2497, 13335), rec("1.0.0.0/24", 2497, 9, 13335)}
	if err := s.Insert(ctx, snap, in); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(ctx, "s1")
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	for _, r := range got { // order within snapshot is not significant; match by prefix
		var want model.Record
		for _, w := range in {
			if w.Prefix == r.Prefix {
				want = w
			}
		}
		if !reflect.DeepEqual(r, want) {
			t.Fatalf("got %+v want %+v", r, want)
		}
	}
	list, err := s.Snapshots(ctx, 13335)
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], snap) {
		t.Fatalf("%+v %v", list, err)
	}
	if other, _ := s.Snapshots(ctx, 1); len(other) != 0 {
		t.Fatal("snapshots leak across ASNs")
	}
}

func TestInsertAtomic(t *testing.T) {
	s := open(t)
	dup := []model.Record{rec("1.1.1.0/24", 1), rec("1.1.1.0/24", 1)} // violates UNIQUE → fails mid-insert
	if err := s.Insert(ctx, Snap{ID: "bad", ASN: 13335, TS: time.Now()}, dup); err == nil {
		t.Fatal("want error")
	}
	if l, _ := s.Snapshots(ctx, 13335); len(l) != 0 {
		t.Fatalf("partial snapshot left behind: %+v", l)
	}
}

func TestEmptySnapshotIsKept(t *testing.T) { // "ASN announced nothing" is data, not an error
	s := open(t)
	if err := s.Insert(ctx, Snap{ID: "e", ASN: 1, TS: time.Now(), Collectors: []string{"x"}}, nil); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Snapshots(ctx, 1); len(l) != 1 {
		t.Fatal("empty snapshot lost")
	}
}
