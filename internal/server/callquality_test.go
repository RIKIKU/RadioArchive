package server

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
)

// TestCallQualityOf (ADR 0069): what a call_end's quality may hold.
func TestCallQualityOf(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want *cp.CallQuality
		ok   bool
	}{
		{``, nil, true},
		{`null`, nil, true},
		{`{"errors":12,"spikes":3,"audio_ms":5100,"freq_error_hz":-42}`, &cp.CallQuality{Errors: 12, Spikes: 3, AudioMS: 5100, FreqErrorHz: -42}, true},
		{`{"errors":0,"spikes":0,"audio_ms":0,"freq_error_hz":0}`, &cp.CallQuality{}, true},
		{`{"errors":-1,"spikes":0,"audio_ms":1,"freq_error_hz":0}`, nil, false},
		{`{"errors":1.5,"spikes":0,"audio_ms":1,"freq_error_hz":0}`, nil, false},
		{`{"errors":1,"spikes":0,"audio_ms":-1,"freq_error_hz":0}`, nil, false},
		{`{"errors":1,"spikes":0,"audio_ms":86400001,"freq_error_hz":0}`, nil, false},
		{`{"errors":1,"spikes":0,"audio_ms":1,"freq_error_hz":100001}`, nil, false},
		{`{"errors":1,"spikes":0,"audio_ms":1,"freq_error_hz":-100001}`, nil, false},
		{`"good"`, nil, false},
		// Past int64, which a reception record's integers are (ADR 0073).
		{`{"errors":9223372036854775808,"spikes":0,"audio_ms":1,"freq_error_hz":0}`, nil, false},
		{`{"errors":0,"spikes":9223372036854775808,"audio_ms":1,"freq_error_hz":0}`, nil, false},
	} {
		got, ok := callQualityOf(json.RawMessage(c.raw))
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, %v; want %+v, %v", c.raw, got, ok, c.want, c.ok)
		}
	}
}

// TestSystemCalls (ADR 0069): what a heartbeat system's calls missed and
// encrypted may hold.
func TestSystemCalls(t *testing.T) {
	seven := uint64(7)
	for _, c := range []struct {
		missed, encrypted string
		want              map[string]uint64
		wantEnc           *uint64
		ok                bool
	}{
		{``, ``, nil, nil, true},
		{`null`, `null`, nil, nil, true},
		{`{"no_recorder":4,"priority":1,"no_source":0}`, `7`, map[string]uint64{"no_recorder": 4, "priority": 1, "no_source": 0}, &seven, true},
		{`{"no_recorder":4,"someday":9}`, ``, map[string]uint64{"no_recorder": 4}, nil, true},
		{`{"someday":9}`, ``, nil, nil, true},
		{`{"no_recorder":-4}`, `7`, nil, nil, false},
		{`{"no_recorder":4}`, `-7`, nil, nil, false},
		{`[4]`, ``, nil, nil, false},
		{``, `"seven"`, nil, nil, false},
	} {
		got, enc, ok := systemCalls(json.RawMessage(c.missed), json.RawMessage(c.encrypted))
		if ok != c.ok || !reflect.DeepEqual(got, c.want) || !reflect.DeepEqual(enc, c.wantEnc) {
			t.Errorf("%s, %s: got %v, %v, %v", c.missed, c.encrypted, got, enc, ok)
		}
	}
}

// TestCallActivityShortName: a call_end gets its call's shortName from its
// call_start, which files its quality (ADR 0069); a call not in progress
// has none.
func TestCallActivityShortName(t *testing.T) {
	a := newCallActivity()
	t0 := time.Unix(1764000000, 0)
	id := cp.CallID{CallNum: 1}
	a.start(7, id, "ex", t0)
	a.heard(7, id, t0.Add(time.Second))
	if sn := a.ended(7, id); sn != "ex" {
		t.Errorf("ended: %q, want ex", sn)
	}
	if sn := a.ended(7, id); sn != "" {
		t.Errorf("ended twice: %q, want none", sn)
	}
	if sn := a.ended(8, id); sn != "" {
		t.Errorf("another recorder's call: %q, want none", sn)
	}
}
