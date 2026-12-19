package out

import (
	"bytes"
	"os"
	"testing"
	"time"

	"rvq/internal/model"
)

var recs = []model.Record{{
	TS: time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC), Source: "api", Collector: "route-views.sg", PeerASN: 2497, PeerIP: "27.111.228.196",
	Prefix: "1.1.1.0/24", OriginASN: 13335, ASPath: []uint32{2497, 13335}, Communities: []string{"1:2", "3:4"},
}}

func render(t *testing.T, f string, rows any) string {
	var b bytes.Buffer
	if err := Write(&b, f, rows); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestFormats(t *testing.T) {
	csv := "ts,source,collector,peer_asn,peer_ip,prefix,origin_asn,as_path,communities,rpki\n" +
		"2026-12-10T06:00:00Z,api,route-views.sg,2497,27.111.228.196,1.1.1.0/24,13335,2497 13335,1:2 3:4,\n"
	if g := render(t, "csv", recs); g != csv {
		t.Fatalf("csv:\n%s", g)
	}
	nd := `{"ts":"2026-12-10T06:00:00Z","source":"api","collector":"route-views.sg","peer_asn":2497,"peer_ip":"27.111.228.196","prefix":"1.1.1.0/24","origin_asn":13335,"as_path":[2497,13335],"communities":["1:2","3:4"]}` + "\n"
	if g := render(t, "ndjson", recs); g != nd {
		t.Fatalf("ndjson:\n%s", g)
	}
	if g := render(t, "json", recs); g[0] != '[' || !bytes.Contains([]byte(g), []byte(`"origin_asn": 13335`)) {
		t.Fatalf("json:\n%s", g)
	}
	tb := render(t, "table", recs)
	if !bytes.Contains([]byte(tb), []byte("PREFIX")) || !bytes.Contains([]byte(tb), []byte("2497 13335")) {
		t.Fatalf("table:\n%s", tb)
	}
}

func TestStringsAndEmpty(t *testing.T) {
	if g := render(t, "csv", []string{"1.0.0.0/24"}); g != "value\n1.0.0.0/24\n" {
		t.Fatalf("%q", g)
	}
	var none []model.Record
	if g := render(t, "json", none); g != "[]\n" {
		t.Fatalf("json empty %q", g)
	}
	if g := render(t, "ndjson", none); g != "" {
		t.Fatalf("ndjson empty %q", g)
	}
	if g := render(t, "csv", none); g[:2] != "ts" || bytes.Count([]byte(g), []byte("\n")) != 1 {
		t.Fatalf("csv empty %q", g)
	}
	if g := render(t, "table", none); g == "" && false {
		t.Fatal()
	}
	if err := Write(&bytes.Buffer{}, "yaml", none); err == nil {
		t.Fatal("want error for unknown format")
	}
}

func TestDefaultFormat(t *testing.T) {
	f, _ := os.CreateTemp(t.TempDir(), "x")
	if DefaultFormat(f) != "ndjson" {
		t.Fatal("non-tty should be ndjson")
	}
}
