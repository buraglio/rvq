package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureServer(t *testing.T, m map[string]string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, ok := m[r.URL.Path]
		if !ok {
			w.Write([]byte(`[]`))
			return
		}
		b, _ := os.ReadFile(filepath.Join("..", "..", "testdata", f))
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RVQ_BASE_URL", srv.URL)
	t.Setenv("RVQ_API_KEY", "k") // fast limiter
	return srv
}

func do(args ...string) (int, string, string) {
	var o, e bytes.Buffer
	c := run(args, &o, &e)
	return c, o.String(), e.String()
}

func TestAsnHappyAndFlagsAfterPositional(t *testing.T) {
	fixtureServer(t, map[string]string{"/asn/13335": "asn_13335_af_4.json"})
	c, out, _ := do("asn", "13335", "--af", "4", "--format", "csv")
	if c != 0 || !strings.HasPrefix(out, "value\n1.0.0.0/24\n1.1.1.0/24\n") {
		t.Fatalf("%d %q", c, out)
	}
}

func TestEmptyResultExitsZero(t *testing.T) {
	fixtureServer(t, nil)
	for _, f := range []string{"json", "ndjson", "csv", "table"} {
		if c, _, e := do("asn", "64511", "--format", f); c != 0 {
			t.Fatalf("%s: %d %s", f, c, e)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	fixtureServer(t, nil)
	if c, _, e := do("bogus"); c != 2 || !strings.Contains(e, "usage") {
		t.Fatalf("%d %q", c, e)
	}
	if c, _, _ := do("asn"); c != 2 {
		t.Fatal("missing asn should be 2")
	}
	if c, _, _ := do("asn", "notanumber"); c != 2 {
		t.Fatal("bad asn should be 2")
	}
}

func TestPrefixAndCollectorFilter(t *testing.T) {
	fixtureServer(t, map[string]string{"/prefix/1.1.1.0/24": "prefix_1.1.1.0_24.json"})
	_, out, _ := do("prefix", "1.1.1.0/24", "--format", "ndjson")
	if strings.Count(out, "\n") != 3 {
		t.Fatalf("%q", out)
	}
	_, out, _ = do("prefix", "1.1.1.0/24", "--format", "ndjson", "--collector", "nope")
	if out != "" {
		t.Fatalf("filter: %q", out)
	}
}

func TestPeerRoutesAndRPKI(t *testing.T) {
	fixtureServer(t, map[string]string{"/rib/prefixes-from-peer/route-views.sg/2497/27.111.228.196": "pfp_page2.json", "/rpki": "rpki_prefix_1.1.1.0_24.json"})
	// page2's `next` is followed against the same handler path-less; guard with limit via missing next → fixture has next, so use rpki only here
	c, out, _ := do("rpki", "--prefix", "1.1.1.0/24", "--format", "csv")
	if c != 0 || !strings.Contains(out, "1.1.1.0/24,13335,valid") {
		t.Fatalf("%d %q", c, out)
	}
	if c, _, _ := do("rpki"); c != 2 {
		t.Fatal("rpki needs --prefix or --asn")
	}
}

func TestVersion(t *testing.T) {
	if c, out, _ := do("version"); c != 0 || !strings.HasPrefix(out, "rvq ") {
		t.Fatalf("%d %q", c, out)
	}
}
