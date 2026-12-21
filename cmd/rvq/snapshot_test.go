package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"rvq/internal/api"
	"rvq/internal/store"
)

func snapServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/rib/collectors":
			fmt.Fprint(w, `["c1","c2"]`)
		case p == "/rib/peers":
			c := r.URL.Query().Get("collector")
			fmt.Fprintf(w, `[{"asn":100,"addr":"10.0.0.1","collector":%q,"prefix_count":5},{"asn":200,"addr":"10.0.0.2","collector":%q,"prefix_count":0}]`, c, c)
		case strings.HasPrefix(p, "/rib/prefixes-from-peer/"):
			if r.URL.Query().Get("regex") != "_13335$" {
				t.Errorf("regex %q", r.URL.Query().Get("regex"))
			}
			fmt.Fprint(w, `{"next":null,"count":1,"results":[{"prefix":"1.1.1.0/24","origin_asn":13335,"as_path":"100 13335","communities":"","timestamp":"2026-12-10T06:00:00Z"}]}`)
		default:
			t.Errorf("unexpected %s", p)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTakeSnapshot(t *testing.T) {
	srv := snapServer(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cl := api.New("k", srv.URL)
	var log strings.Builder
	sn, n, err := takeSnapshot(context.Background(), cl, st, 13335, nil, 0, &log)
	if err != nil || n != 2 { // peer with prefix_count 0 is skipped: 1 peer × 2 collectors
		t.Fatalf("n=%d err=%v", n, err)
	}
	if len(sn.Collectors) != 2 || sn.Source != "api" {
		t.Fatalf("%+v", sn)
	}
	recs, _ := st.Load(context.Background(), sn.ID)
	if len(recs) != 2 || recs[0].Prefix != "1.1.1.0/24" {
		t.Fatalf("%+v", recs)
	}
}

func TestSnapshotRequiresASN(t *testing.T) {
	if c, _, _ := do("snapshot"); c != 2 {
		t.Fatal("want 2")
	}
}

func TestSnapshotScope(t *testing.T) {
	srv := snapServer(t)
	t.Setenv("RVQ_BASE_URL", srv.URL)
	t.Setenv("RVQ_API_KEY", "k")
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"missing", nil, 2},
		{"empty collector", []string{"--collector", ""}, 2},
		{"conflicting collectors", []string{"--collector", "c1", "--all-collectors"}, 2},
		{"peer overflow", []string{"--peer-asn", "4294967296"}, 2},
		{"collector", []string{"--collector", "c1"}, 0},
		{"peer", []string{"--peer-asn", "100"}, 0},
		{"all", []string{"--all-collectors"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"snapshot", "--asn", "13335", "--store", filepath.Join(t.TempDir(), "s.db")}, tc.args...)
			if code, _, stderr := do(args...); code != tc.want {
				t.Fatalf("code=%d stderr=%s", code, stderr)
			}
		})
	}
}
