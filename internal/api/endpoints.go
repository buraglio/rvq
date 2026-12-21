package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"time"

	"rvq/internal/model"
)

type Peer struct {
	ASN         uint32 `json:"asn"`
	Addr        string `json:"addr"`
	Collector   string `json:"collector"`
	PrefixCount int    `json:"prefix_count"`
}

type RPKIState struct {
	Prefix    string    `json:"prefix"`
	OriginASN uint32    `json:"origin_asn,omitempty"`
	State     string    `json:"state"`
	TS        time.Time `json:"ts"`
	Source    string    `json:"source"`
}

type PeerRouteFilter struct {
	Regex       string
	Communities []string
	Limit       int // max total records (0 = all); also used as page size, server clamps it
}

// NormRPKI unifies the API's two spellings (/prefix: not-found, /rpki: notfound).
func NormRPKI(s string) string {
	if s == "notfound" {
		return "not-found"
	}
	return s
}

func afQ(af string) url.Values {
	q := url.Values{}
	if af != "" {
		q.Set("af", af)
	}
	return q
}

func u32(n uint32) string { return strconv.FormatUint(uint64(n), 10) }

// ASN returns the prefixes originated by asn (the API gives prefix strings only).
func (c *Client) ASN(ctx context.Context, asn uint32, af string) ([]string, error) {
	var out []string
	err := c.Get(ctx, "/asn/"+u32(asn), afQ(af), &out)
	return out, err
}

type prefixResult struct {
	Prefix string `json:"prefix"`
	Origin uint32 `json:"origin_asn"`
	RPKI   string `json:"rpki_state"`
	Peers  []struct {
		PeerASN   uint32    `json:"peer_asn"`
		PeerAddr  string    `json:"peer_addr"`
		Collector string    `json:"collector"`
		ASPath    string    `json:"as_path"`
		Comms     string    `json:"communities"`
		TS        time.Time `json:"timestamp"`
	} `json:"reporting_peers"`
}

func (c *Client) prefixResults(ctx context.Context, p string, strict bool) ([]prefixResult, error) {
	q := url.Values{}
	if strict {
		q.Set("strict-match", "yes")
	}
	var raw []prefixResult
	if err := c.Get(ctx, "/prefix/"+p, q, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// Prefix returns one Record per reporting peer, with RPKI state set.
func (c *Client) Prefix(ctx context.Context, p string, strict bool) ([]model.Record, error) {
	raw, err := c.prefixResults(ctx, p, strict)
	if err != nil {
		return nil, err
	}
	var out []model.Record
	for _, g := range raw {
		for _, r := range g.Peers {
			out = append(out, model.Record{TS: r.TS, Source: "api", Collector: r.Collector, PeerASN: r.PeerASN, PeerIP: r.PeerAddr,
				Prefix: g.Prefix, OriginASN: g.Origin, ASPath: model.ParsePath(r.ASPath), Communities: model.ParseComms(r.Comms), RPKI: NormRPKI(g.RPKI)})
		}
	}
	return out, nil
}

func (c *Client) Peers(ctx context.Context, af string, asn uint32, collector string) ([]Peer, error) {
	q := afQ(af)
	if asn != 0 {
		q.Set("asn", u32(asn))
	}
	if collector != "" {
		q.Set("collector", collector)
	}
	var out []Peer
	err := c.Get(ctx, "/rib/peers", q, &out)
	return out, err
}

func (c *Client) Collectors(ctx context.Context) ([]string, error) {
	var out []string
	err := c.Get(ctx, "/rib/collectors", nil, &out)
	return out, err
}

func (c *Client) Adjacent(ctx context.Context, asn uint32, af, collector string) ([]Peer, error) {
	q := afQ(af)
	if collector != "" {
		q.Set("collector", collector)
	}
	var out []Peer
	err := c.Get(ctx, "/rib/adjacent-asn/"+u32(asn), q, &out)
	return out, err
}

func (c *Client) PeerRoutes(ctx context.Context, collector string, peerASN uint32, peerIP string, f PeerRouteFilter) ([]model.Record, error) {
	return c.peerRoutesMax(ctx, collector, peerASN, peerIP, f, f.Limit)
}

var errStop = errors.New("stop")

// peerRoutesMax stops after maxRecs records (0 = all).
func (c *Client) peerRoutesMax(ctx context.Context, collector string, peerASN uint32, peerIP string, f PeerRouteFilter, maxRecs int) ([]model.Record, error) {
	q := url.Values{}
	if f.Regex != "" {
		q.Set("regex", f.Regex)
	}
	for _, cm := range f.Communities {
		q.Add("community", cm)
	}
	// Ask for the biggest page; the server clamps to its cap (1000 guest, 10000 key). Default page is only 100/1000.
	page := 10000
	if f.Limit > 0 && f.Limit < page {
		page = f.Limit
	}
	q.Set("limit", strconv.Itoa(page))
	path := "/rib/prefixes-from-peer/" + collector + "/" + u32(peerASN) + "/" + peerIP
	var out []model.Record
	err := c.Paginate(ctx, path, q, func(raw json.RawMessage) error {
		var r struct {
			Prefix string    `json:"prefix"`
			Origin uint32    `json:"origin_asn"`
			Path   string    `json:"as_path"`
			Comms  string    `json:"communities"`
			TS     time.Time `json:"timestamp"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return err
		}
		out = append(out, model.Record{TS: r.TS, Source: "api", Collector: collector, PeerASN: peerASN, PeerIP: peerIP,
			Prefix: r.Prefix, OriginASN: r.Origin, ASPath: model.ParsePath(r.Path), Communities: model.ParseComms(r.Comms)})
		if maxRecs > 0 && len(out) >= maxRecs {
			return errStop
		}
		return nil
	})
	if errors.Is(err, errStop) {
		err = nil
	}
	return out, err
}

// RPKIPrefix: {"pfx":{"asn":[{"13335":"valid"}],"timestamp":..}}
func (c *Client) RPKIPrefix(ctx context.Context, p string) ([]RPKIState, error) {
	var raw map[string]struct {
		ASN []map[string]string `json:"asn"`
		TS  time.Time           `json:"timestamp"`
	}
	if err := c.Get(ctx, "/rpki", url.Values{"prefix": {p}}, &raw); err != nil {
		return nil, err
	}
	var out []RPKIState
	for pfx, v := range raw {
		for _, m := range v.ASN {
			for a, st := range m {
				n, _ := strconv.ParseUint(a, 10, 32)
				out = append(out, RPKIState{Prefix: pfx, OriginASN: uint32(n), State: NormRPKI(st), TS: v.TS, Source: "rpki"})
			}
		}
	}
	if len(out) != 0 {
		return out, nil
	}
	// The aggregate RPKI view can lack routes present in the live collector view.
	routes, err := c.prefixResults(ctx, p, true)
	if err != nil {
		return nil, err
	}
	want, err := netip.ParsePrefix(p)
	if err != nil {
		return nil, err
	}
	for _, route := range routes {
		got, err := netip.ParsePrefix(route.Prefix)
		if err != nil || got.Masked() != want.Masked() || route.RPKI == "" {
			continue
		}
		out = append(out, RPKIState{Prefix: route.Prefix, OriginASN: route.Origin, State: NormRPKI(route.RPKI), Source: "prefix"})
	}
	return out, nil
}

// RPKIASN: {"asn":{"timestamp":..,"prefix":[{"pfx":"valid"}]}}
func (c *Client) RPKIASN(ctx context.Context, asn uint32) ([]RPKIState, error) {
	var raw map[string]struct {
		TS     time.Time           `json:"timestamp"`
		Prefix []map[string]string `json:"prefix"`
	}
	if err := c.Get(ctx, "/rpki", url.Values{"asn": {u32(asn)}}, &raw); err != nil {
		return nil, err
	}
	var out []RPKIState
	for _, v := range raw {
		for _, m := range v.Prefix {
			for p, st := range m {
				out = append(out, RPKIState{Prefix: p, OriginASN: asn, State: NormRPKI(st), TS: v.TS, Source: "rpki"})
			}
		}
	}
	return out, nil
}
