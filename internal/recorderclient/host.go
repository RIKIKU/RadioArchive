package recorderclient

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
)

// The recorder host's CPU, load and memory for the heartbeat (ADR 0067),
// read from /proc. In the client's container these files show the whole
// host, not the container: /proc/stat, /proc/loadavg, /proc/meminfo and
// /proc/cpuinfo aren't namespaced, and the recorder host's compose file
// mounts nothing over them. That is what's wanted: the host's size is what
// a site buys.

// userHZ is the kernel's USER_HZ, the unit of /proc/stat's times. It's 100
// on every architecture Linux runs the client on (it's part of the ABI,
// whatever the kernel's own tick). The server's cores-busy figure is
// busy / total × CPUs, which doesn't depend on it.
const userHZ = 100

// hostReader reads the host's stats. The CPU model is read once: it
// doesn't change while the client runs.
type hostReader struct {
	proc     fs.FS
	model    string
	modelSet bool
}

func newHostReader() *hostReader { return &hostReader{proc: os.DirFS("/proc")} }

// read returns the host's stats, or nil if /proc/stat, /proc/loadavg or
// /proc/meminfo can't be read (not Linux): the heartbeat then has no host.
func (h *hostReader) read() *cp.HostStats {
	if h == nil || h.proc == nil {
		return nil
	}
	s, err := readHost(h.proc)
	if err != nil {
		return nil
	}
	if !h.modelSet {
		h.model, h.modelSet = "", true
		if b, err := fs.ReadFile(h.proc, "cpuinfo"); err == nil {
			h.model = parseCPUModel(b)
		}
	}
	s.CPUModel = h.model
	return s
}

// readHost reads stat, loadavg and meminfo from proc.
func readHost(proc fs.FS) (*cp.HostStats, error) {
	var s cp.HostStats
	b, err := fs.ReadFile(proc, "stat")
	if err != nil {
		return nil, err
	}
	if s.CPUBusyS, s.CPUTotalS, s.CPUs, err = parseStat(b); err != nil {
		return nil, err
	}
	if b, err = fs.ReadFile(proc, "loadavg"); err != nil {
		return nil, err
	}
	if s.Load1, s.Load5, s.Load15, err = parseLoadavg(b); err != nil {
		return nil, err
	}
	if b, err = fs.ReadFile(proc, "meminfo"); err != nil {
		return nil, err
	}
	if s.MemTotalBytes, s.MemAvailableBytes, err = parseMeminfo(b); err != nil {
		return nil, err
	}
	return &s, nil
}

// parseStat reads /proc/stat's aggregate "cpu" line, in seconds summed over
// every CPU, and counts the "cpuN" lines. The fields are user, nice,
// system, idle, iowait, irq, softirq, steal, guest and guest_nice; guest
// time is already in user and nice, so it isn't added again. Busy is every
// mode but idle and iowait.
func parseStat(b []byte) (busy, total float64, cpus int, err error) {
	found := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		if f[0] != "cpu" {
			if _, err := strconv.Atoi(f[0][3:]); err == nil {
				cpus++
			}
			continue
		}
		if len(f) < 5 {
			return 0, 0, 0, fmt.Errorf("stat: cpu line has %d fields", len(f)-1)
		}
		var j [8]uint64
		for i := 0; i < len(j) && i+1 < len(f); i++ {
			if j[i], err = strconv.ParseUint(f[i+1], 10, 64); err != nil {
				return 0, 0, 0, fmt.Errorf("stat: cpu field %d: %w", i+1, err)
			}
		}
		var sum uint64
		for _, v := range j {
			sum += v
		}
		idle := j[3] + j[4]
		busy, total, found = float64(sum-idle)/userHZ, float64(sum)/userHZ, true
	}
	if !found {
		return 0, 0, 0, errors.New("stat: no cpu line")
	}
	if cpus == 0 {
		return 0, 0, 0, errors.New("stat: no cpuN lines")
	}
	return busy, total, cpus, nil
}

// parseLoadavg reads /proc/loadavg's first three fields.
func parseLoadavg(b []byte) (l1, l5, l15 float64, err error) {
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return 0, 0, 0, fmt.Errorf("loadavg: %d fields", len(f))
	}
	var v [3]float64
	for i := range v {
		if v[i], err = strconv.ParseFloat(f[i], 64); err != nil || v[i] < 0 {
			return 0, 0, 0, fmt.Errorf("loadavg: field %d: %q", i+1, f[i])
		}
	}
	return v[0], v[1], v[2], nil
}

// parseMeminfo reads MemTotal and MemAvailable, in bytes.
func parseMeminfo(b []byte) (total, avail uint64, err error) {
	var gotT, gotA bool
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok || (k != "MemTotal" && k != "MemAvailable") {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			return 0, 0, fmt.Errorf("meminfo: %s has no value", k)
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("meminfo: %s: %w", k, err)
		}
		if len(f) > 1 && f[1] == "kB" {
			n *= 1024
		}
		if k == "MemTotal" {
			total, gotT = n, true
		} else {
			avail, gotA = n, true
		}
	}
	if !gotT || !gotA {
		return 0, 0, errors.New("meminfo: no MemTotal or MemAvailable")
	}
	return total, avail, nil
}

// parseCPUModel returns /proc/cpuinfo's first "model name" (x86, and arm64
// on newer kernels), else its "Model" (a board's name on arm64), else
// "Hardware", else "". Spaces are collapsed.
func parseCPUModel(b []byte) string {
	found := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Join(strings.Fields(v), " ")
		if _, seen := found[k]; !seen && v != "" {
			found[k] = v
		}
	}
	for _, k := range []string{"model name", "Model", "Hardware"} {
		if v := found[k]; v != "" {
			return v
		}
	}
	return ""
}
