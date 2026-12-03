package server

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"sync"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
	"github.com/RIKIKU/RadioArchive/internal/telemetry"
)

// The recorder's call quality (ADR 0069): how well each call was decoded,
// from its call_end, and each system's calls missed and encrypted, from the
// heartbeat. Both are only for the metrics, so a bad one is dropped and
// counted, never closes the socket, and never stops the call_end or
// heartbeat it came with. They're kept by recorder and the system's
// shortName, never by talkgroup or frequency.

// Bounds on a call's quality: a day of audio, and a tuning error no
// recorder's frequency-locked loop could have.
const (
	maxQualityAudioMS = 24 * 60 * 60 * 1000
	maxFreqErrorHz    = 100_000
)

// callQualityOf reads a call_end's quality. None (a client from before ADR
// 0069, or a plugin that sent none) gives nil and ok; one that isn't a
// valid quality gives nil and not ok, for the caller to count.
func callQualityOf(raw json.RawMessage) (*cp.CallQuality, bool) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, true
	}
	var q cp.CallQuality
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, false
	}
	// A count past int64 can't be a reception record's integer (ADR 0073),
	// nor any real call's.
	if q.AudioMS < 0 || q.AudioMS > maxQualityAudioMS || q.FreqErrorHz < -maxFreqErrorHz || q.FreqErrorHz > maxFreqErrorHz ||
		q.Errors > math.MaxInt64 || q.Spikes > math.MaxInt64 {
		return nil, false
	}
	return &q, true
}

// systemCalls reads a heartbeat system's calls missed and encrypted. None
// gives nil and ok. A reason the server doesn't know is left out (a newer
// client's); counts that aren't non-negative integers give nil and not ok,
// for the caller to count.
func systemCalls(missedRaw, encryptedRaw json.RawMessage) (map[string]uint64, *uint64, bool) {
	var missed map[string]uint64
	if len(missedRaw) > 0 && !bytes.Equal(missedRaw, []byte("null")) {
		var all map[string]uint64
		if err := json.Unmarshal(missedRaw, &all); err != nil {
			return nil, nil, false
		}
		for reason, n := range all {
			if slices.Contains(cp.MissedReasons, reason) {
				if missed == nil {
					missed = map[string]uint64{}
				}
				missed[reason] = n
			}
		}
	}
	var encrypted *uint64
	if len(encryptedRaw) > 0 && !bytes.Equal(encryptedRaw, []byte("null")) {
		var n uint64
		if err := json.Unmarshal(encryptedRaw, &n); err != nil {
			return nil, nil, false
		}
		encrypted = &n
	}
	return missed, encrypted, true
}

// callQuality sums the quality of each recorder's calls by system, since
// the API started.
type callQuality struct {
	mu sync.Mutex
	by map[int64]map[string]*systemQuality // by recorder ID, then shortName
}

type systemQuality struct {
	audioS    float64
	errors    uint64
	spikes    uint64
	errorRate *telemetry.Hist
	freqError *telemetry.Hist
}

func newCallQuality() *callQuality {
	return &callQuality{by: map[int64]map[string]*systemQuality{}}
}

// add counts one call's quality.
func (c *callQuality) add(rec int64, shortName string, q *cp.CallQuality) {
	c.mu.Lock()
	defer c.mu.Unlock()
	systems := c.by[rec]
	if systems == nil {
		systems = map[string]*systemQuality{}
		c.by[rec] = systems
	}
	s := systems[shortName]
	if s == nil {
		s = &systemQuality{errorRate: telemetry.NewHist(telemetry.RecorderCallErrorRate),
			freqError: telemetry.NewHist(telemetry.RecorderCallFreqError)}
		systems[shortName] = s
	}
	audioS := float64(q.AudioMS) / 1000
	s.audioS += audioS
	s.errors += q.Errors
	s.spikes += q.Spikes
	if q.AudioMS > 0 {
		s.errorRate.Observe(float64(q.Errors) / audioS)
	}
	s.freqError.Observe(float64(q.FreqErrorHz))
}

// write writes a recorder's call quality, system by system.
func (c *callQuality) write(w *telemetry.Writer, rec int64, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for sn, s := range c.by[rec] {
		w.Set(telemetry.RecorderCallAudio, s.audioS, name, sn)
		w.Set(telemetry.RecorderCallErrors, float64(s.errors), name, sn)
		w.Set(telemetry.RecorderCallSpikes, float64(s.spikes), name, sn)
		w.Histogram(telemetry.RecorderCallErrorRate, s.errorRate, name, sn)
		w.Histogram(telemetry.RecorderCallFreqError, s.freqError, name, sn)
	}
}

// writeSystemCalls writes a connected recorder's calls missed and encrypted
// by system, from its client's last heartbeat.
func writeSystemCalls(w *telemetry.Writer, name string, systems map[string]cp.SystemRate) {
	for sn, s := range systems {
		for _, reason := range cp.MissedReasons {
			if n, ok := s.CallsMissed[reason]; ok {
				w.Set(telemetry.RecorderCallsMissed, float64(n), name, sn, reason)
			}
		}
		if n := s.CallsEncrypted; n != nil {
			w.Set(telemetry.RecorderCallsEncrypted, float64(*n), name, sn)
		}
	}
}
