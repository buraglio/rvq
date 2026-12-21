package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// serve maps request path+query → fixture file.
func serve(t *testing.T, m map[string]string) (*Client, *[]string) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.RequestURI())
		f, ok := m[r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s", r.URL.RequestURI())
			w.WriteHeader(404)
			return
		}
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", f))
		if err != nil {
			t.Fatal(err)
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return fast(New("", srv.URL)), &seen
}

var ctx = context.Background()

func TestASN(t *testing.T) {
	c, _ := serve(t, map[string]string{"/asn/13335": "asn_13335_af_4.json"})
	p, err := c.ASN(ctx, 13335, "4")
	if err != nil || len(p) != 5 || p[1] != "1.1.1.0/24" {
		t.Fatalf("%v %v", p, err)
	}
}

func TestPrefix(t *testing.T) {
	c, seen := serve(t, map[string]string{"/prefix/1.1.1.0/24": "prefix_1.1.1.0_24.json"})
	r, err := c.Prefix(ctx, "1.1.1.0/24", true)
	if err != nil || len(r) != 3 {
		t.Fatalf("%v %v", r, err)
	}
	x := r[0]
	if x.Collector != "ix-br2.gru" || x.PeerASN != 28329 || x.OriginASN != 13335 || x.RPKI != "valid" || len(x.ASPath) != 3 || x.Source != "api" {
		t.Fatalf("%+v", x)
	}
	if (*seen)[0] != "/prefix/1.1.1.0/24?strict-match=yes" {
		t.Fatalf("url %s", (*seen)[0])
	}
}

func TestPrefixIPv6Path(t *testing.T) {
	c, seen := serve(t, map[string]string{"/prefix/2001:db8::/32": "prefix_1.1.1.0_24.json"})
	if _, err := c.Prefix(ctx, "2001:db8::/32", false); err != nil {
		t.Fatal(err)
	}
	if (*seen)[0] != "/prefix/2001:db8::/32" {
		t.Fatalf("url %s", (*seen)[0])
	}
}

func TestPeersCollectorsAdjacent(t *testing.T) {
	c, _ := serve(t, map[string]string{"/rib/peers": "rib_peers_sg.json", "/rib/collectors": "rib_collectors.json", "/rib/adjacent-asn/13335": "rib_adjacent-asn_13335.json"})
	p, err := c.Peers(ctx, "", 0, "route-views.sg")
	if err != nil || len(p) != 4 || p[0].ASN != 983 || p[2].PrefixCount != 1086204 {
		t.Fatalf("%v %v", p, err)
	}
	cs, _ := c.Collectors(ctx)
	if len(cs) != 10 || cs[0] != "amsix.ams" {
		t.Fatal(cs)
	}
	a, _ := c.Adjacent(ctx, 13335, "", "")
	if len(a) != 3 || a[0].Collector != "amsix.ams" {
		t.Fatal(a)
	}
}

func TestPeerRoutesPaginatesAndFilters(t *testing.T) {
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f := "pfp_page1.json"
		if r.URL.Query().Get("start_after") != "" {
			f = "pfp_page2.json"
		}
		if n == 0 && r.URL.Query().Get("regex") != "_13335$" {
			t.Errorf("regex %q", r.URL.Query().Get("regex"))
		}
		n++
		b, _ := os.ReadFile(filepath.Join("..", "..", "testdata", f))
		w.Write(b)
	}))
	defer srv.Close()
	// page2 fixture links to a further page; stop at 6 records
	c := fast(New("", srv.URL))
	recs, err := c.peerRoutesMax(ctx, "route-views.sg", 2497, "27.111.228.196", PeerRouteFilter{Regex: "_13335$"}, 6)
	if err != nil || len(recs) != 6 {
		t.Fatalf("%d %v", len(recs), err)
	}
	r := recs[0]
	if r.Prefix != "1.0.0.0/24" || r.PeerASN != 2497 || r.PeerIP != "27.111.228.196" || r.Collector != "route-views.sg" || r.OriginASN != 13335 || r.TS.Year() != 2026 {
		t.Fatalf("%+v", r)
	}
}

func TestRPKI(t *testing.T) {
	c, _ := serve(t, map[string]string{"/rpki": "rpki_prefix_1.1.1.0_24.json"})
	s, err := c.RPKIPrefix(ctx, "1.1.1.0/24")
	if err != nil || len(s) != 1 || s[0].OriginASN != 13335 || s[0].State != "valid" {
		t.Fatalf("%v %v", s, err)
	}
	c2, _ := serve(t, map[string]string{"/rpki": "rpki_asn_13335.json"})
	s, err = c2.RPKIASN(ctx, 13335)
	if err != nil || len(s) != 3 || s[1].Prefix != "1.1.1.0/24" {
		t.Fatalf("%v %v", s, err)
	}
}

func TestRPKIStateNormalized(t *testing.T) {
	if NormRPKI("notfound") != "not-found" || NormRPKI("not-found") != "not-found" || NormRPKI("valid") != "valid" {
		t.Fatal("norm")
	}
}

func TestRPKIPrefixFallback(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.RequestURI())
		switch r.URL.Path {
		case "/rpki":
			w.Write([]byte(`{"2602:fc59::/40":null}`))
		case "/prefix/2602:fc59::/40":
			w.Write([]byte(`[{"prefix":"2602:fc59::/40","origin_asn":19625,"rpki_state":"valid","reporting_peers":[]},{"prefix":"2602:fc00::/32","origin_asn":1,"rpki_state":"invalid"}]`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	s, err := fast(New("", srv.URL)).RPKIPrefix(ctx, "2602:fc59::/40")
	if err != nil || len(s) != 1 || s[0].OriginASN != 19625 || s[0].State != "valid" || s[0].Source != "prefix" || !s[0].TS.IsZero() {
		t.Fatalf("%+v %v", s, err)
	}
	if len(seen) != 2 || seen[1] != "/prefix/2602:fc59::/40?strict-match=yes" {
		t.Fatalf("requests: %v", seen)
	}
}

func TestPeerRoutesLimitStopsEarly(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Query().Get("limit") != "2" {
			t.Errorf("limit %q", r.URL.Query().Get("limit"))
		}
		b, _ := os.ReadFile(filepath.Join("..", "..", "testdata", "pfp_page2.json")) // always has a next link
		w.Write(b)
	}))
	defer srv.Close()
	recs, err := fast(New("", srv.URL)).PeerRoutes(ctx, "c", 1, "1.1.1.1", PeerRouteFilter{Limit: 2})
	if err != nil || len(recs) != 2 || hits != 1 {
		t.Fatalf("%d recs %d hits %v", len(recs), hits, err)
	}
}

func TestPeerRoutesDefaultsToMaxPage(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query().Get("limit")
		w.Write([]byte(`{"next":null,"count":0,"results":[]}`))
	}))
	defer srv.Close()
	if _, err := fast(New("", srv.URL)).PeerRoutes(ctx, "c", 1, "1.1.1.1", PeerRouteFilter{}); err != nil || got != "10000" {
		t.Fatalf("limit %q %v", got, err)
	}
}
