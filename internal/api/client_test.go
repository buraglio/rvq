package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fast(c *Client) *Client { c.minGap = 0; c.backoff = time.Millisecond; return c }

func TestPaginateFollowsNext(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("start_after") {
		case "":
			fmt.Fprint(w, `{"next":"/p?start_after=b","count":2,"results":["a","b"]}`)
		case "b":
			fmt.Fprint(w, `{"next":"/p?start_after=c","count":1,"results":["c"]}`)
		default:
			fmt.Fprint(w, `{"next":null,"count":1,"results":["d"]}`)
		}
	}))
	defer srv.Close()
	var got []string
	err := fast(New("", srv.URL)).Paginate(context.Background(), "/p", nil, func(raw json.RawMessage) error {
		var s string
		json.Unmarshal(raw, &s)
		got = append(got, s)
		return nil
	})
	if err != nil || strings.Join(got, "") != "abcd" {
		t.Fatalf("got %v err %v", got, err)
	}
}

func TestRetryOn429(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) == 1 {
			w.WriteHeader(429)
			return
		}
		fmt.Fprint(w, `["x"]`)
	}))
	defer srv.Close()
	var out []string
	if err := fast(New("", srv.URL)).Get(context.Background(), "/p", nil, &out); err != nil || len(out) != 1 || n != 2 {
		t.Fatalf("out %v n %d err %v", out, n, err)
	}
}

func TestAPIKeyHeader(t *testing.T) {
	var hdr string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header.Get("Api-Key")
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()
	var out []string
	fast(New("k1", srv.URL)).Get(context.Background(), "/p", nil, &out)
	if hdr != "k1" {
		t.Fatalf("header %q", hdr)
	}
	fast(New("", srv.URL)).Get(context.Background(), "/p", nil, &out)
	if hdr != "" {
		t.Fatalf("guest sent header %q", hdr)
	}
}

func TestInvalidKeyError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer srv.Close()
	err := fast(New("bad", srv.URL)).Get(context.Background(), "/p", nil, new([]string))
	if err == nil || !strings.Contains(err.Error(), "invalid API key") {
		t.Fatalf("err %v", err)
	}
}

func TestRateLimitGap(t *testing.T) {
	if New("", "x").minGap != time.Second || New("k", "x").minGap != 100*time.Millisecond {
		t.Fatal("wrong gaps")
	}
}

func TestFollowsGuestRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/rib/c", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/guest/rib/c", 302) })
	mux.HandleFunc("/guest/rib/c", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `["ok"]`) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var out []string
	if err := fast(New("", srv.URL)).Get(context.Background(), "/rib/c", nil, &out); err != nil || out[0] != "ok" {
		t.Fatalf("%v %v", out, err)
	}
}
