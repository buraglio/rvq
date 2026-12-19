package diff

import (
	"testing"

	"rvq/internal/model"
)

func r(col, prefix string, origin uint32, comms string, path ...uint32) model.Record {
	return model.Record{Source: "api", Collector: col, PeerASN: 100, PeerIP: "10.0.0.1", Prefix: prefix, OriginASN: origin, ASPath: path, Communities: model.ParseComms(comms)}
}

func types(ev []Event) map[string]string { // prefix → type
	m := map[string]string{}
	for _, e := range ev {
		m[e.Collector+"/"+e.Prefix] = e.Type
	}
	return m
}

func TestEventTypes(t *testing.T) {
	a := []model.Record{
		r("c1", "p-same", 9, "1:1", 100, 9),
		r("c1", "p-gone", 9, "", 100, 9),
		r("c1", "p-path", 9, "", 100, 5, 9),
		r("c1", "p-origin", 9, "", 100, 9),
		r("c1", "p-comm", 9, "1:1 2:2", 100, 9),
	}
	b := []model.Record{
		r("c1", "p-same", 9, "1:1", 100, 9),
		r("c1", "p-new", 9, "", 100, 9),
		r("c1", "p-path", 9, "", 100, 6, 9),
		r("c1", "p-origin", 7, "", 100, 7),
		r("c1", "p-comm", 9, "2:2 3:3", 100, 9),
	}
	got := types(Compare(a, b, []string{"c1"}, []string{"c1"}))
	want := map[string]string{"c1/p-gone": "withdraw", "c1/p-new": "announce", "c1/p-path": "path-change", "c1/p-origin": "origin-change", "c1/p-comm": "community-change"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: got %q want %q (all %v)", k, got[k], v, got)
		}
	}
}

func TestCommunityOrderIgnored(t *testing.T) {
	a := []model.Record{r("c1", "p", 9, "1:1 2:2", 100, 9)}
	b := []model.Record{r("c1", "p", 9, "2:2 1:1", 100, 9)}
	if ev := Compare(a, b, []string{"c1"}, []string{"c1"}); len(ev) != 0 {
		t.Fatalf("%v", ev)
	}
}

func TestMissingCollectorIsGapNotWithdraw(t *testing.T) {
	a := []model.Record{r("c1", "p1", 9, "", 100, 9), r("c2", "p2", 9, "", 100, 9)}
	b := []model.Record{r("c1", "p1", 9, "", 100, 9)} // c2 was not collected this time
	ev := Compare(a, b, []string{"c1", "c2"}, []string{"c1"})
	if len(ev) != 1 || ev[0].Type != "gap" || ev[0].Collector != "c2" {
		t.Fatalf("%+v", ev)
	}
}

func TestNewCollectorIsGapNotAnnounce(t *testing.T) {
	b := []model.Record{r("c3", "p", 9, "", 100, 9)}
	ev := Compare(nil, b, []string{"c1"}, []string{"c1", "c3"})
	if len(ev) != 1 || ev[0].Type != "gap" || ev[0].Collector != "c3" {
		t.Fatalf("%+v", ev)
	}
}

func TestEmptyBothNoEvents(t *testing.T) {
	if ev := Compare(nil, nil, []string{"c1"}, []string{"c1"}); len(ev) != 0 {
		t.Fatal(ev)
	}
}

func TestCoverageMismatchWithoutRecordsIsGap(t *testing.T) {
	ev := Compare(nil, nil, []string{"c1", "c2"}, []string{"c1"})
	if len(ev) != 1 || ev[0].Collector != "c2" || ev[0].Type != "gap" {
		t.Fatalf("%+v", ev)
	}
}
