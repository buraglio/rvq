// Package model holds the normalized route record shared by all sources.
package model

import (
	"strconv"
	"strings"
	"time"
)

type Record struct {
	TS          time.Time `json:"ts"`
	Source      string    `json:"source"` // api | mrt
	Collector   string    `json:"collector"`
	PeerASN     uint32    `json:"peer_asn"`
	PeerIP      string    `json:"peer_ip"`
	Prefix      string    `json:"prefix"`
	OriginASN   uint32    `json:"origin_asn"`
	ASPath      []uint32  `json:"as_path"`
	Communities []string  `json:"communities"`
	RPKI        string    `json:"rpki,omitempty"` // only set by `prefix`
}

// ParsePath turns "2497 13335" into []uint32; AS-set members are flattened.
func ParsePath(s string) []uint32 {
	var out []uint32
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '{' || r == '}' }) {
		if n, err := strconv.ParseUint(f, 10, 32); err == nil {
			out = append(out, uint32(n))
		}
	}
	return out
}

func ParseComms(s string) []string { return strings.Fields(s) }

func PathString(p []uint32) string {
	parts := make([]string, len(p))
	for i, a := range p {
		parts[i] = strconv.FormatUint(uint64(a), 10)
	}
	return strings.Join(parts, " ")
}
