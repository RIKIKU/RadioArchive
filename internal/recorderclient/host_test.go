package recorderclient

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
)

// The fixtures in testdata/proc are made up, in the shape of the real
// files: an x86 host with four CPUs, and an arm64 board whose cpuinfo has
// no "model name", only the board's "Model".
func TestHostReaderFixtures(t *testing.T) {
	for _, tt := range []struct {
		dir  string
		want cp.HostStats
	}{
		{"x86", cp.HostStats{
			// user+nice+system+idle+iowait+irq+softirq+steal = 95600
			// jiffies; idle+iowait = 81500; guest (400) is in user.
			CPUBusyS: 141, CPUTotalS: 956, CPUs: 4,
			Load1: 0.52, Load5: 0.61, Load15: 0.70,
			MemTotalBytes: 8_000_000 * 1024, MemAvailableBytes: 5_000_000 * 1024,
			CPUModel: "Example CPU 1000 @ 2.00GHz",
		}},
		{"arm64", cp.HostStats{
			CPUBusyS: 50, CPUTotalS: 200, CPUs: 4,
			Load1: 1.25, Load5: 1.10, Load15: 0.95,
			MemTotalBytes: 4_000_000 * 1024, MemAvailableBytes: 3_000_000 * 1024,
			CPUModel: "Example Board Rev 1.0",
		}},
	} {
		h := &hostReader{proc: os.DirFS(filepath.Join("testdata", "proc", tt.dir))}
		got := h.read()
		if got == nil || *got != tt.want {
			t.Errorf("%s: read = %+v\nwant %+v", tt.dir, got, tt.want)
		}
	}
}

// TestHostReaderMissing: without /proc's files (not Linux) the heartbeat
// has no host, and a cpuinfo without a model gives none.
func TestHostReaderMissing(t *testing.T) {
	if s := (&hostReader{proc: fstest.MapFS{}}).read(); s != nil {
		t.Errorf("read of an empty /proc = %+v, want nil", s)
	}
	if s := (*hostReader)(nil).read(); s != nil {
		t.Errorf("nil reader = %+v", s)
	}
	m := fstest.MapFS{"cpuinfo": {Data: []byte("processor\t: 0\n")}}
	for _, f := range []string{"stat", "loadavg", "meminfo"} {
		b, err := os.ReadFile(filepath.Join("testdata", "proc", "x86", f))
		if err != nil {
			t.Fatal(err)
		}
		m[f] = &fstest.MapFile{Data: b}
	}
	s := (&hostReader{proc: m}).read()
	if s == nil || s.CPUModel != "" || s.CPUs != 4 {
		t.Errorf("read without a model = %+v", s)
	}
	// Each file missing in turn: no host.
	for _, f := range []string{"stat", "loadavg", "meminfo"} {
		mm := fstest.MapFS{}
		for k, v := range m {
			if k != f {
				mm[k] = v
			}
		}
		if s := (&hostReader{proc: mm}).read(); s != nil {
			t.Errorf("without %s: %+v, want nil", f, s)
		}
	}
}

func TestParseStatErrors(t *testing.T) {
	for _, in := range []string{
		"",
		"intr 1 2 3\n",
		"cpu 1 2 3\ncpu0 1 2 3 4\n", // too few fields
		"cpu 1 2 x 4 5 6 7 8\ncpu0 1 2 3 4 5 6 7\n", // not a number
		"cpu 1 2 3 4 5 6 7 8\n",                     // no cpuN lines
	} {
		if _, _, _, err := parseStat([]byte(in)); err == nil {
			t.Errorf("parseStat(%q) gave no error", in)
		}
	}
	// An old kernel's four fields are enough.
	busy, total, n, err := parseStat([]byte("cpu 100 0 100 800\ncpu0 100 0 100 800\n"))
	if err != nil || busy != 2 || total != 10 || n != 1 {
		t.Errorf("four fields: %v %v %v %v", busy, total, n, err)
	}
}

func TestParseLoadavgAndMeminfoErrors(t *testing.T) {
	for _, in := range []string{"", "0.1 0.2", "0.1 x 0.3 1/2 3", "-1 0 0 1/2 3"} {
		if _, _, _, err := parseLoadavg([]byte(in)); err == nil {
			t.Errorf("parseLoadavg(%q) gave no error", in)
		}
	}
	for _, in := range []string{"", "MemTotal: 10 kB\n", "MemTotal: x kB\nMemAvailable: 1 kB\n", "MemTotal:\nMemAvailable: 1 kB\n"} {
		if _, _, err := parseMeminfo([]byte(in)); err == nil {
			t.Errorf("parseMeminfo(%q) gave no error", in)
		}
	}
}

// TestHeartbeatCarriesHost: the heartbeat sends the host's stats as the
// "host" object of ADR 0067, and leaves the field out when there are none,
// so the JSON is what a server from before ADR 0067 always had.
func TestHeartbeatCarriesHost(t *testing.T) {
	r := newRig()
	r.e.host = &hostReader{proc: os.DirFS(filepath.Join("testdata", "proc", "x86"))}
	r.e.heartbeat()
	b, err := json.Marshal(r.e.heartbeat())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	host, ok := m["host"].(map[string]any)
	if !ok {
		t.Fatalf("heartbeat has no host: %s", b)
	}
	want := map[string]any{"cpu_busy_s": 141.0, "cpu_total_s": 956.0, "cpus": 4.0, "load1": 0.52, "load5": 0.61, "load15": 0.70,
		"mem_total_bytes": 8192000000.0, "mem_available_bytes": 5120000000.0, "cpu_model": "Example CPU 1000 @ 2.00GHz"}
	for k, v := range want {
		if host[k] != v {
			t.Errorf("host.%s = %v, want %v", k, host[k], v)
		}
	}
	if len(host) != len(want) {
		t.Errorf("host = %v", host)
	}

	r.e.host = &hostReader{proc: fstest.MapFS{}}
	b, _ = json.Marshal(r.e.heartbeat())
	m = nil
	_ = json.Unmarshal(b, &m)
	if _, ok := m["host"]; ok {
		t.Errorf("heartbeat without /proc has host: %s", b)
	}
}
