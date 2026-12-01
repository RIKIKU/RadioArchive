package server

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
)

// maxHostCPUs bounds the CPUs a recorder host may claim.
const maxHostCPUs = 4096

// maxCPUModel bounds the CPU model, a label value (telemetry allows 100
// bytes for a name).
const maxCPUModel = 100

// unknownCPUModel is the CPU model of a host whose /proc/cpuinfo names
// none.
const unknownCPUModel = "unknown"

// hostStats reads a heartbeat's host (ADR 0067). No host (a client from
// before ADR 0067, or one that can't read /proc) gives nil and ok. One that
// isn't a valid host gives nil and not ok, for the caller to count: the
// heartbeat is taken without it.
func hostStats(raw json.RawMessage) (*cp.HostStats, bool) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, true
	}
	var h cp.HostStats
	if err := json.Unmarshal(raw, &h); err != nil {
		return nil, false
	}
	for _, v := range []float64{h.CPUBusyS, h.CPUTotalS, h.Load1, h.Load5, h.Load15} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, false
		}
	}
	if h.CPUs < 1 || h.CPUs > maxHostCPUs || h.CPUBusyS > h.CPUTotalS || h.MemAvailableBytes > h.MemTotalBytes {
		return nil, false
	}
	h.CPUModel = cpuModelLabel(h.CPUModel)
	return &h, true
}

// cpuModelLabel makes a CPU model fit to be a label value: printable
// characters only, spaces collapsed, at most maxCPUModel bytes, and
// "unknown" when nothing is left.
func cpuModelLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	for len(s) > maxCPUModel {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return unknownCPUModel
	}
	return s
}
