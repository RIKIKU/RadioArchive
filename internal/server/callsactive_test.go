package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
	"github.com/RIKIKU/RadioArchive/internal/gate"
)

// TestCallActivityLostEnd: a call whose end was lost stops counting once
// nothing has been heard of it for gate.LiveIdle, the live feed's rule; one
// still sending frames keeps counting; an ended one stops at once; and a
// call_start resent after a reconnect isn't a new call.
func TestCallActivityLostEnd(t *testing.T) {
	a := newCallActivity()
	t0 := time.Unix(1764000000, 0)
	lost, talking, ended := cp.CallID{CallNum: 1}, cp.CallID{CallNum: 2}, cp.CallID{CallNum: 3}
	a.start(7, lost, "ex", t0)
	a.start(7, talking, "ex", t0)
	a.start(7, ended, "ex", t0)
	a.start(8, lost, "ex", t0)                     // another recorder's call 1
	a.start(7, talking, "ex", t0.Add(time.Second)) // resent after a reconnect
	check := func(at time.Time, want7, want8 int) {
		t.Helper()
		active, started := a.counts(at)
		if active[7] != want7 || active[8] != want8 || started[7] != 3 || started[8] != 1 {
			t.Errorf("at +%s: active %v, started %v; want %d and %d active, 3 and 1 started", at.Sub(t0), active, started, want7, want8)
		}
	}
	check(t0, 3, 1)
	a.ended(7, ended)
	check(t0, 2, 1)
	for s := 10; s <= 120; s += 10 {
		a.heard(7, talking, t0.Add(time.Duration(s)*time.Second))
	}
	check(t0.Add(gate.LiveIdle), 2, 1)
	check(t0.Add(gate.LiveIdle+time.Second), 1, 0) // the lost ends are forgotten
	check(t0.Add(120*time.Second+gate.LiveIdle+time.Second), 0, 0)

	// heard doesn't start a call it never saw start, or bring back one
	// forgotten.
	a.heard(7, lost, t0.Add(10*time.Minute))
	check(t0.Add(10*time.Minute), 0, 0)
}

// TestCallActivityPrunesOnStart: with no scrapes, a lost end is still
// forgotten when the recorder starts its next call, so the map can't grow.
func TestCallActivityPrunesOnStart(t *testing.T) {
	a := newCallActivity()
	t0 := time.Unix(1764000000, 0)
	for i := range 100 {
		a.start(1, cp.CallID{CallNum: int64(i)}, "ex", t0.Add(time.Duration(i)*2*gate.LiveIdle))
	}
	if n := len(a.seen[1]); n != 1 {
		t.Errorf("%d calls held, want 1", n)
	}
}

func TestHostStats(t *testing.T) {
	good := `{"cpu_busy_s":1,"cpu_total_s":2,"cpus":4,"load1":0.5,"load5":0.4,"load15":0.3,"mem_total_bytes":100,"mem_available_bytes":50,"cpu_model":"Example CPU"}`
	if h, ok := hostStats(json.RawMessage(good)); !ok || h == nil || h.CPUs != 4 || h.CPUModel != "Example CPU" {
		t.Errorf("good host: %+v %v", h, ok)
	}
	for _, none := range []string{"", "null"} {
		if h, ok := hostStats(json.RawMessage(none)); !ok || h != nil {
			t.Errorf("%q: %+v %v, want nil and ok", none, h, ok)
		}
	}
	noModel := strings.Replace(good, `"cpu_model":"Example CPU"`, `"cpu_model":""`, 1)
	if h, ok := hostStats(json.RawMessage(noModel)); !ok || h.CPUModel != "unknown" {
		t.Errorf("no model: %+v %v", h, ok)
	}
	for _, bad := range []string{
		`[]`, `{"cpus":"4"}`,
		strings.Replace(good, `"cpus":4`, `"cpus":0`, 1),
		strings.Replace(good, `"cpus":4`, `"cpus":5000`, 1),
		strings.Replace(good, `"cpu_busy_s":1`, `"cpu_busy_s":3`, 1), // busy over total
		strings.Replace(good, `"load1":0.5`, `"load1":-1`, 1),
		strings.Replace(good, `"mem_available_bytes":50`, `"mem_available_bytes":200`, 1),
		strings.Replace(good, `"mem_total_bytes":100`, `"mem_total_bytes":-1`, 1),
	} {
		if h, ok := hostStats(json.RawMessage(bad)); ok || h != nil {
			t.Errorf("%s: %+v %v, want refused", bad, h, ok)
		}
	}
}

func TestCPUModelLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Example CPU  1000\t@ 2.00GHz ": "Example CPU 1000 @ 2.00GHz",
		"bad\x00byte\xff":               "bad byte",
		"   ":                           "unknown",
		strings.Repeat("é", 60):         strings.Repeat("é", 50), // 100 bytes, whole runes
	} {
		if got := cpuModelLabel(in); got != want {
			t.Errorf("cpuModelLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
