package clientproto

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	f := Frame{CallID: CallID{SysNum: 3, CallNum: 4182, StartTime: 1764000000}, Seq: 7, Packet: []byte{0x08, 1, 2}}
	b := AppendFrame(nil, f)
	// The byte table in ADR 0002: kind, reserved, sys_num, call_num,
	// start_time, frame_seq, packet. Little-endian.
	want := []byte{1, 0, 3, 0, 0x56, 0x10, 0, 0, 0, 0, 0, 0, 0x00, 0x81, 0x24, 0x69, 0, 0, 0, 0, 7, 0, 0, 0, 0x08, 1, 2}
	if !bytes.Equal(b, want) {
		t.Fatalf("frame = % x\nwant    % x", b, want)
	}
	got, err := DecodeFrame(b)
	if err != nil || got.CallID != f.CallID || got.Seq != 7 || !bytes.Equal(got.Packet, f.Packet) {
		t.Fatalf("decode = %+v, %v", got, err)
	}
}

func TestDecodeFrameErrors(t *testing.T) {
	ok := AppendFrame(nil, Frame{Packet: []byte{1}})
	for _, tt := range []struct {
		name string
		b    []byte
		want error
	}{
		{"short", ok[:23], ErrFrameShort},
		{"unknown kind", append([]byte{2}, ok[1:]...), ErrUnknownKind},
		{"empty packet", ok[:24], ErrPacketLength},
		{"packet too long", append(ok[:24:24], make([]byte, MaxOpusPacket+1)...), ErrPacketLength},
	} {
		if _, err := DecodeFrame(tt.b); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
}

// TestCallQualityWire (ADR 0069): the new fields are left out when there's
// nothing to send, so a call_end or heartbeat without them reads as before
// to an older server, and are written as ADR 0002 shows when there is.
func TestCallQualityWire(t *testing.T) {
	id := CallID{SysNum: 0, CallNum: 1, StartTime: 2}
	for _, c := range []struct {
		name string
		v    any
		want string
	}{
		{"call_end without quality", CallEnd{Type: TypeCallEnd, CallID: id, StopTimeMS: 3, PatchedTalkgroups: []int32{}},
			`{"type":"call_end","sys_num":0,"call_num":1,"start_time":2,"stop_time_ms":3,"patched_talkgroups":[]}`},
		{"call_end with quality", CallEnd{Type: TypeCallEnd, CallID: id, StopTimeMS: 3, PatchedTalkgroups: []int32{},
			Quality: &CallQuality{Errors: 12, Spikes: 3, AudioMS: 5100, FreqErrorHz: -42}},
			`{"type":"call_end","sys_num":0,"call_num":1,"start_time":2,"stop_time_ms":3,"patched_talkgroups":[],"quality":{"errors":12,"spikes":3,"audio_ms":5100,"freq_error_hz":-42}}`},
		{"system without counts", SystemRate{ShortName: "ex", SystemType: "p25", DecodeRate: 38.7},
			`{"sys_num":0,"short_name":"ex","system_type":"p25","decode_rate":38.7}`},
		{"system with counts", SystemRate{ShortName: "ex", SystemType: "p25", DecodeRate: 38.7,
			CallsMissed: map[string]uint64{MissedNoRecorder: 4, MissedPriority: 1, MissedNoSource: 0}, CallsEncrypted: new(uint64)},
			`{"sys_num":0,"short_name":"ex","system_type":"p25","decode_rate":38.7,"calls_missed":{"no_recorder":4,"no_source":0,"priority":1},"calls_encrypted":0}`},
	} {
		b, err := json.Marshal(c.v)
		if err != nil || string(b) != c.want {
			t.Errorf("%s:\n got %s (%v)\nwant %s", c.name, b, err, c.want)
		}
	}
}
