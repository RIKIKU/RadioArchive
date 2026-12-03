package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
	"github.com/RIKIKU/RadioArchive/internal/otlplog"
	"github.com/RIKIKU/RadioArchive/internal/server"
	"github.com/RIKIKU/RadioArchive/internal/telemetry"
)

// receptionSink keeps the reception records the server emits (ADR 0073),
// and passes them on to fwd when a test sets one.
type receptionSink struct {
	mu      sync.Mutex
	records []otlplog.Record
	fwd     server.ReceptionLog
}

func (s *receptionSink) Emit(r otlplog.Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, r)
	if s.fwd != nil {
		s.fwd.Emit(r)
	}
}

func (s *receptionSink) all() []otlplog.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]otlplog.Record(nil), s.records...)
}

// byCall is the records' attributes by the call ID they hold.
func (s *receptionSink) byCall() map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, r := range s.all() {
		attrs := map[string]any{}
		for _, a := range r.Attrs {
			if a.IsInt {
				attrs[a.Key] = a.Int
			} else {
				attrs[a.Key] = a.Str
			}
		}
		out[attrs[telemetry.ReceptionCallID].(string)] = attrs
	}
	return out
}

// TestIntegrationReceptionRecords (R128, ADR 0073): an admitted call whose
// call_end carries its quality gets one reception record, with its ID,
// recorder, system and the four numbers, timed at its end, and nothing of
// its talkgroup or units, a hidden talkgroup's call too. A call_end without
// quality (a client before ADR 0069), a bad quality, a refused call, a
// withdrawn one and one whose patch became ignored as it ended get none.
func TestIntegrationReceptionRecords(t *testing.T) {
	e := newEnv(t)
	rec := e.liveRecorder(t)
	now := time.Now().Truncate(time.Millisecond)
	stop := now.Add(9 * time.Second)
	endWith := func(id cp.CallID, q *cp.CallQuality, patched ...int32) {
		t.Helper()
		if patched == nil {
			patched = []int32{}
		}
		send(t, rec.c, cp.CallEnd{Type: "call_end", CallID: id, StopTimeMS: stop.UnixMilli(), PatchedTalkgroups: patched, Quality: q})
	}
	good := &cp.CallQuality{Errors: 12, Spikes: 0, AudioMS: 9000, FreqErrorHz: -110}

	public, publicID := rec.start(1001, nil, 5001, now.UnixMilli())
	endWith(public, good)
	hidden, hiddenID := rec.start(1003, nil, 9003, now.UnixMilli())
	endWith(hidden, &cp.CallQuality{Errors: 0, Spikes: 1, AudioMS: 4000, FreqErrorHz: 25})

	// None of these is sent.
	old, oldID := rec.start(1001, nil, 5002, now.UnixMilli())
	endWith(old, nil)
	bad, badID := rec.start(1001, nil, 5003, now.UnixMilli())
	send(t, rec.c, map[string]any{"type": "call_end", "sys_num": bad.SysNum, "call_num": bad.CallNum, "start_time": bad.StartTime,
		"stop_time_ms": stop.UnixMilli(), "patched_talkgroups": []int32{}, "quality": map[string]any{"errors": -1, "spikes": 0, "audio_ms": 1, "freq_error_hz": 0}})
	// 1004 is ignored: the call is refused at its start, and has no row.
	rec.n++
	refused := cp.CallID{SysNum: 0, CallNum: rec.n, StartTime: now.Unix()}
	send(t, rec.c, cp.CallStart{Type: "call_start", CallID: refused, ShortName: "ex", Talkgroup: 1004, Unit: 5004,
		PatchedTalkgroups: []int32{}, StartTimeMS: now.UnixMilli()})
	endWith(refused, good)
	withdrawn, withdrawnID := rec.start(1001, nil, 5005, now.UnixMilli())
	send(t, rec.c, cp.CallEnd{Type: "call_end", CallID: withdrawn, StopTimeMS: stop.UnixMilli(), PatchedTalkgroups: []int32{},
		Withdrawn: true, Quality: good})
	// Patched with ignored 1004 as it ends: refused then.
	patched, patchedID := rec.start(1001, nil, 5006, now.UnixMilli())
	endWith(patched, good, 1004)
	// A call_end for a call this socket never started (another socket's,
	// or one the server never heard of) sends nothing.
	endWith(cp.CallID{SysNum: 0, CallNum: 999999, StartTime: now.Unix()}, good)

	// A barrier: the socket handles messages in order.
	last, lastID := rec.start(1002, nil, 5007, now.UnixMilli())
	endWith(last, good)
	waitUntil(t, "the barrier's record", func() bool { _, ok := e.reception.byCall()[lastID]; return ok })

	got := e.reception.byCall()
	want := map[string]any{
		telemetry.ReceptionCallID: publicID, telemetry.ReceptionRecorder: rec.name, telemetry.ReceptionShortName: "ex",
		telemetry.ReceptionDecodeErrors: int64(12), telemetry.ReceptionSpikes: int64(0),
		telemetry.ReceptionAudioMS: int64(9000), telemetry.ReceptionFreqErrorHz: int64(-110),
	}
	if !reflect.DeepEqual(got[publicID], want) {
		t.Errorf("the public call's record:\n got %v\nwant %v", got[publicID], want)
	}
	if h := got[hiddenID]; h == nil || h[telemetry.ReceptionSpikes] != int64(1) || h[telemetry.ReceptionFreqErrorHz] != int64(25) {
		t.Errorf("the hidden talkgroup's call's record: %v", h)
	}
	for what, id := range map[string]string{"no quality": oldID, "a bad quality": badID, "withdrawn": withdrawnID, "patched with an ignored talkgroup": patchedID} {
		if _, ok := got[id]; ok {
			t.Errorf("a record for the call with %s", what)
		}
	}
	if n := len(e.reception.all()); n != 3 {
		t.Errorf("%d records; want 3 (public, hidden, the barrier): %v", n, got)
	}
	for _, r := range e.reception.all() {
		if r.Body != telemetry.ReceptionBody || !r.Time.Equal(stop) {
			t.Errorf("record %q at %v; want %q at the call's end, %v", r.Body, r.Time, telemetry.ReceptionBody, stop)
		}
		keys := []string{}
		for _, a := range r.Attrs {
			keys = append(keys, a.Key)
		}
		if !reflect.DeepEqual(keys, telemetry.ReceptionKeys) {
			t.Errorf("attributes %v; want exactly %v", keys, telemetry.ReceptionKeys)
		}
	}
}

// TestIntegrationReceptionToOTLP (ADR 0073): through the binary's exporter
// to a fake OTLP/HTTP endpoint, a call's record arrives as OTLP/JSON with
// service.name radioarchive, and the exporter counts it sent on /metrics.
func TestIntegrationReceptionToOTLP(t *testing.T) {
	type kv struct {
		Key   string `json:"key"`
		Value struct {
			StringValue *string `json:"stringValue"`
			IntValue    *string `json:"intValue"`
		} `json:"value"`
	}
	var (
		mu  sync.Mutex
		got []map[string]string
		svc string
	)
	otlp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req struct {
			ResourceLogs []struct {
				Resource struct {
					Attributes []kv `json:"attributes"`
				} `json:"resource"`
				ScopeLogs []struct {
					LogRecords []struct {
						Body struct {
							StringValue string `json:"stringValue"`
						} `json:"body"`
						Attributes []kv `json:"attributes"`
					} `json:"logRecords"`
				} `json:"scopeLogs"`
			} `json:"resourceLogs"`
		}
		if r.URL.Path != "/v1/logs" || json.Unmarshal(b, &req) != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, rl := range req.ResourceLogs {
			svc = *rl.Resource.Attributes[0].Value.StringValue
			for _, lr := range rl.ScopeLogs[0].LogRecords {
				m := map[string]string{"body": lr.Body.StringValue}
				for _, a := range lr.Attributes {
					if a.Value.IntValue != nil {
						m[a.Key] = *a.Value.IntValue
					} else {
						m[a.Key] = *a.Value.StringValue
					}
				}
				got = append(got, m)
			}
		}
	}))
	defer otlp.Close()
	exp, err := otlplog.New(otlplog.Config{Endpoint: otlp.URL + "/v1/logs", Service: telemetry.ReceptionService,
		Metric: telemetry.ReceptionRecords, Every: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go exp.Run(ctx)

	e := newEnv(t)
	e.reception.mu.Lock()
	e.reception.fwd = exp
	e.reception.mu.Unlock()
	rec := e.liveRecorder(t)
	now := time.Now()
	id, rowID := rec.start(1001, nil, 5001, now.UnixMilli())
	send(t, rec.c, cp.CallEnd{Type: "call_end", CallID: id, StopTimeMS: now.Add(5 * time.Second).UnixMilli(), PatchedTalkgroups: []int32{},
		Quality: &cp.CallQuality{Errors: 3, Spikes: 2, AudioMS: 5100, FreqErrorHz: -42}})
	waitUntil(t, "the record at the endpoint", func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 1 })
	mu.Lock()
	want := map[string]string{"body": "call reception", "radioarchive.call_id": rowID, "radioarchive.recorder": rec.name,
		"radioarchive.short_name": "ex", "radioarchive.decode_errors": "3", "radioarchive.spikes": "2",
		"radioarchive.audio_ms": "5100", "radioarchive.freq_error_hz": "-42"}
	if !reflect.DeepEqual(got[0], want) || svc != "radioarchive" {
		t.Errorf("at the endpoint: %v from %q;\nwant %v from radioarchive", got[0], svc, want)
	}
	mu.Unlock()
	reg := telemetry.NewRegistry(telemetry.All)
	reg.Add(exp)
	wantMetrics(t, string(reg.Write(ctx)), `radioarchive_reception_records_total{result="sent"} 1`)
}
