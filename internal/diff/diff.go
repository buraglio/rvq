// Package diff turns two snapshots of the same source into change events.
package diff

import (
	"sort"
	"time"

	"rvq/internal/model"
)

type Event struct {
	Type      string        `json:"type"` // announce|withdraw|path-change|origin-change|community-change|gap
	TS        time.Time     `json:"ts"`   // time of snapshot b; set by the caller
	Collector string        `json:"collector"`
	PeerASN   uint32        `json:"peer_asn"`
	PeerIP    string        `json:"peer_ip"`
	Prefix    string        `json:"prefix"`
	Old       *model.Record `json:"old,omitempty"`
	New       *model.Record `json:"new,omitempty"`
}

type key struct{ collector, peer, prefix string }

func index(rs []model.Record) map[key]*model.Record {
	m := make(map[key]*model.Record, len(rs))
	for i := range rs {
		m[key{rs[i].Collector, rs[i].PeerIP, rs[i].Prefix}] = &rs[i]
	}
	return m
}

func set(ss []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range ss {
		m[s] = true
	}
	return m
}

func samePath(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameComms(a, b []string) bool {
	sa, sb := set(a), set(b)
	if len(sa) != len(sb) {
		return false
	}
	for k := range sa {
		if !sb[k] {
			return false
		}
	}
	return true
}

// Compare diffs b against a. covA/covB list the collectors each snapshot covered: a record
// present on one side only counts as announce/withdraw only if the other side covered its collector,
// otherwise one "gap" event is emitted per collector instead.
func Compare(a, b []model.Record, covA, covB []string) []Event {
	ca, cb := set(covA), set(covB)
	ia, ib := index(a), index(b)
	var ev []Event
	gaps := map[string]bool{}
	gap := func(c string) {
		if !gaps[c] {
			gaps[c] = true
			ev = append(ev, Event{Type: "gap", Collector: c})
		}
	}
	for k, rb := range ib {
		ra, ok := ia[k]
		switch {
		case !ok && !ca[k.collector]:
			gap(k.collector)
		case !ok:
			ev = append(ev, Event{Type: "announce", Collector: k.collector, PeerASN: rb.PeerASN, PeerIP: k.peer, Prefix: k.prefix, New: rb})
		case ra.OriginASN != rb.OriginASN:
			ev = append(ev, Event{Type: "origin-change", Collector: k.collector, PeerASN: rb.PeerASN, PeerIP: k.peer, Prefix: k.prefix, Old: ra, New: rb})
		case !samePath(ra.ASPath, rb.ASPath):
			ev = append(ev, Event{Type: "path-change", Collector: k.collector, PeerASN: rb.PeerASN, PeerIP: k.peer, Prefix: k.prefix, Old: ra, New: rb})
		case !sameComms(ra.Communities, rb.Communities):
			ev = append(ev, Event{Type: "community-change", Collector: k.collector, PeerASN: rb.PeerASN, PeerIP: k.peer, Prefix: k.prefix, Old: ra, New: rb})
		}
	}
	for k, ra := range ia {
		if _, ok := ib[k]; ok {
			continue
		}
		if !cb[k.collector] {
			gap(k.collector)
			continue
		}
		ev = append(ev, Event{Type: "withdraw", Collector: k.collector, PeerASN: ra.PeerASN, PeerIP: k.peer, Prefix: k.prefix, Old: ra})
	}
	// any collector covered by only one side has no baseline, even with no records
	for c := range cb {
		if !ca[c] {
			gap(c)
		}
	}
	for c := range ca {
		if !cb[c] {
			gap(c)
		}
	}
	sort.Slice(ev, func(i, j int) bool {
		x, y := ev[i], ev[j]
		if x.Collector != y.Collector {
			return x.Collector < y.Collector
		}
		if x.PeerIP != y.PeerIP {
			return x.PeerIP < y.PeerIP
		}
		if x.Prefix != y.Prefix {
			return x.Prefix < y.Prefix
		}
		return x.Type < y.Type
	})
	return ev
}
