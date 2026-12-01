package recorderclient

import (
	"math"
	"slices"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
	rp "github.com/RIKIKU/RadioArchive/internal/recorderproto"
)

// The recorder's call quality (ADR 0069), relayed from the plugin to the
// server: how well each call was decoded, on its call_end, and each
// system's calls missed and encrypted, in the heartbeat. The client passes
// on what's in range and drops the rest; it never drops the call_end or
// the heartbeat for it.

// maxAudioMS bounds a call's audio: a day.
const maxAudioMS = 24 * 60 * 60 * 1000

// callQuality is a call_end's quality for the server, or nil when the
// plugin sent none (one from before 0.3.0) or any of it is out of range.
func callQuality(q *rp.CallQuality) *cp.CallQuality {
	if q == nil || q.Errors < 0 || q.Spikes < 0 || q.AudioMS < 0 || q.AudioMS > maxAudioMS ||
		q.FreqErrorHz < math.MinInt32 || q.FreqErrorHz > math.MaxInt32 {
		return nil
	}
	return &cp.CallQuality{Errors: uint64(q.Errors), Spikes: uint64(q.Spikes), AudioMS: q.AudioMS, FreqErrorHz: int32(q.FreqErrorHz)}
}

// systemRate is a plugin heartbeat's system for the server's heartbeat,
// with the calls missed by each reason the server knows and the calls
// encrypted, where the plugin sent them and they aren't negative.
func systemRate(s rp.SystemRate) cp.SystemRate {
	out := cp.SystemRate{SysNum: s.SysNum, ShortName: s.ShortName, SystemType: s.SystemType, DecodeRate: s.DecodeRate}
	for reason, n := range s.CallsMissed {
		if n < 0 || !slices.Contains(cp.MissedReasons, reason) {
			continue
		}
		if out.CallsMissed == nil {
			out.CallsMissed = map[string]uint64{}
		}
		out.CallsMissed[reason] = uint64(n)
	}
	if n := s.CallsEncrypted; n != nil && *n >= 0 {
		v := uint64(*n)
		out.CallsEncrypted = &v
	}
	return out
}
