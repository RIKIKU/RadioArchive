package recorderclient

import (
	"reflect"
	"testing"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
	rp "github.com/RIKIKU/RadioArchive/internal/recorderproto"
)

// TestEngineRelaysCallQuality (ADR 0069): a call_end's quality goes on the
// live call_end, and is left out when the plugin sent none or sent it out
// of range; the call_end and its upload go either way.
func TestEngineRelaysCallQuality(t *testing.T) {
	for _, c := range []struct {
		name string
		q    *rp.CallQuality
		want map[string]any
	}{
		{"quality", &rp.CallQuality{Errors: 12, Spikes: 3, AudioMS: 5100, FreqErrorHz: -42},
			map[string]any{"errors": 12.0, "spikes": 3.0, "audio_ms": 5100.0, "freq_error_hz": -42.0}},
		{"plugin before 0.3.0", nil, nil},
		{"negative errors", &rp.CallQuality{Errors: -1, AudioMS: 5100}, nil},
		{"a day and more of audio", &rp.CallQuality{AudioMS: maxAudioMS + 1}, nil},
		{"tuning error past int32", &rp.CallQuality{AudioMS: 1, FreqErrorHz: 1 << 40}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig()
			ce := rp.CallEnd{Identity: rp.Identity{CallNum: 9, StartTime: 1764000000, ShortName: "ex"}, Talkgroup: 1001,
				StartTimeMS: 1764000000100, StopTimeMS: 1764000002100, Freq: 851000000, TDMASlot: -1,
				PatchedTalkgroups: []int32{}, Filename: "/x.wav", Quality: c.q,
				Transmissions: []rp.CallEndTransmission{{Unit: 3, StartTimeMS: 1764000000100, StopTimeMS: 1764000002100}}}
			b, _ := rp.EncodeControl(1, 0, ce)
			r.e.handle(b)
			ends := r.live.events(cp.TypeCallEnd)
			if len(ends) != 1 || len(r.up.recs) != 1 {
				t.Fatalf("call_ends %v, uploads %d", ends, len(r.up.recs))
			}
			got, _ := ends[0]["quality"].(map[string]any)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("quality %v, want %v", got, c.want)
			}
		})
	}
}

// TestEngineRelaysCallsMissed (ADR 0069): the plugin's per-system counts of
// calls missed and encrypted go in the heartbeat, less reasons the server
// wouldn't know and negative counts; a plugin before 0.3.0 sends none and
// the heartbeat has none.
func TestEngineRelaysCallsMissed(t *testing.T) {
	r := newRig()
	enc, bad := int64(7), int64(-1)
	hb := rp.Heartbeat{TimeMS: 1, PluginVersion: "0.3.0", Systems: []rp.SystemRate{
		{SysNum: 0, ShortName: "ex", SystemType: "p25", DecodeRate: 38.7,
			CallsMissed:    map[string]int64{rp.MissedNoRecorder: 4, rp.MissedPriority: 1, rp.MissedNoSource: 0, "someday": 9},
			CallsEncrypted: &enc},
		{SysNum: 1, ShortName: "ey", SystemType: "p25", DecodeRate: 40,
			CallsMissed: map[string]int64{rp.MissedNoRecorder: -3}, CallsEncrypted: &bad},
		{SysNum: 2, ShortName: "ez", SystemType: "p25", DecodeRate: 40},
	}}
	b, _ := rp.EncodeControl(1, 0, hb)
	r.e.handle(b)
	got := r.e.heartbeat().Systems
	seven := uint64(7)
	want := []cp.SystemRate{
		{SysNum: 0, ShortName: "ex", SystemType: "p25", DecodeRate: 38.7,
			CallsMissed:    map[string]uint64{cp.MissedNoRecorder: 4, cp.MissedPriority: 1, cp.MissedNoSource: 0},
			CallsEncrypted: &seven},
		{SysNum: 1, ShortName: "ey", SystemType: "p25", DecodeRate: 40},
		{SysNum: 2, ShortName: "ez", SystemType: "p25", DecodeRate: 40},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("heartbeat systems\n got %+v\nwant %+v", got, want)
	}
}
