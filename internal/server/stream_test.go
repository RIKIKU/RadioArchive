//go:build cgo

package server_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	gomp3 "github.com/hajimehoshi/go-mp3"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
	"github.com/RIKIKU/RadioArchive/internal/limits"
	"github.com/RIKIKU/RadioArchive/internal/oggopus"
	"github.com/RIKIKU/RadioArchive/internal/opus"
	"github.com/RIKIKU/RadioArchive/internal/public"
	"github.com/RIKIKU/RadioArchive/internal/server"
	"github.com/RIKIKU/RadioArchive/internal/speaker"
)

// The speaker stream (SPEC.md R138-R141, A70-A73; ADR 0081), over HTTP, as
// a speaker fetches it. Each call is a tone of its own, encoded as the
// recorder client encodes, so what a stream plays says which calls it was
// given.

const (
	toneNorth  = 440.0  // a public call on 1001
	toneFG     = 800.0  // a public call on 1002
	toneHidden = 1300.0 // a hidden or ignored talkgroup's, or a patch with one
	toneOther  = 2100.0
)

// tonePackets is ms of a tone as Opus packets.
func tonePackets(t *testing.T, hz float64, ms int) [][]byte {
	t.Helper()
	enc, err := opus.NewEncoder(8000)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	var out [][]byte
	for n := 0; n < ms*8; n += enc.FrameSamples() {
		pcm := make([]int16, enc.FrameSamples())
		for i := range pcm {
			pcm[i] = int16(12000 * math.Sin(2*math.Pi*hz*float64(n+i)/8000))
		}
		p, err := enc.Encode(pcm)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, bytes.Clone(p))
	}
	return out
}

// say sends packets as live frames, from seq 0, all at once.
func (r *liveRec) say(id cp.CallID, ps [][]byte) {
	r.t.Helper()
	for i, p := range ps {
		send(r.t, r.c, cp.AppendFrame(nil, cp.Frame{CallID: id, Seq: uint32(i), Packet: p}))
	}
}

// playing is one speaker's stream, read as it comes.
type playing struct {
	t    *testing.T
	resp *http.Response
	mu   sync.Mutex
	b    []byte
	err  error
	done chan struct{}
	stop func()
}

func (e *env) play(t *testing.T, query string, h http.Header) *playing {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r, err := http.NewRequestWithContext(ctx, "GET", e.srv.URL+public.StreamPath+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range h {
		r.Header[k] = v
	}
	// A connection of its own, closed with the stream.
	resp, err := (&http.Transport{DisableKeepAlives: true}).RoundTrip(r)
	if err != nil {
		t.Fatal(err)
	}
	p := &playing{t: t, resp: resp, done: make(chan struct{}), stop: cancel}
	t.Cleanup(cancel)
	go func() {
		defer close(p.done)
		defer resp.Body.Close()
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			p.mu.Lock()
			p.b = append(p.b, buf[:n]...)
			p.err = err
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return p
}

// level is how loud hz is in a piece of decoded sound, 0 to 1.
func level(pcm []float64, hz float64) float64 {
	var re, im float64
	for i, v := range pcm {
		s, c := math.Sincos(2 * math.Pi * hz * float64(i) / 48000)
		re, im = re+v*c, im+v*s
	}
	return math.Hypot(re, im) / float64(max(len(pcm), 1)) * 2
}

// tones is how many ms of each tone has been played so far.
func (p *playing) tones() map[float64]int {
	p.t.Helper()
	p.mu.Lock()
	b := bytes.Clone(p.b[:len(p.b)/speaker.FrameBytes*speaker.FrameBytes])
	p.mu.Unlock()
	out := map[float64]int{}
	if len(b) < 2*speaker.FrameBytes {
		return out
	}
	d, err := gomp3.NewDecoder(bytes.NewReader(b))
	if err != nil {
		p.t.Fatal(err)
	}
	raw, err := io.ReadAll(d)
	if err != nil {
		p.t.Fatal(err)
	}
	const win = 960 // 20 ms
	for ; len(raw) >= win*4; raw = raw[win*4:] {
		pcm := make([]float64, win)
		for i := range pcm {
			pcm[i] = float64(int16(binary.LittleEndian.Uint16(raw[i*4:]))) / 32768
		}
		for _, hz := range []float64{toneNorth, toneFG, toneHidden, toneOther} {
			if level(pcm, hz) > 0.05 {
				out[hz] += 20
			}
		}
	}
	return out
}

func (p *playing) wait(what string, hz float64, ms int) {
	p.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		got := p.tones()
		if got[hz] >= ms {
			return
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: heard %v after 15 s, want %d ms of %v Hz", what, got, ms, hz)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A70: a stream is MP3 from its first byte, starts with silence at once,
// plays the set's calls live, whole and one after another, and goes on.
func TestIntegrationA70Stream(t *testing.T) {
	e := newEnv(t)
	rec := e.liveRecorder(t)
	p := e.play(t, "?set=1001,1002p", nil)
	if p.resp.StatusCode != 200 || p.resp.Header.Get("Content-Type") != "audio/mpeg" ||
		p.resp.Header.Get("Cache-Control") != "no-store" || p.resp.Header.Get("X-Accel-Buffering") != "no" ||
		p.resp.ContentLength != -1 {
		t.Fatalf("the stream's answer: %d %v", p.resp.StatusCode, p.resp.Header)
	}
	if c := p.resp.Header.Get("Set-Cookie"); c != "" {
		t.Errorf("it sets a cookie: %s", c)
	}
	now := time.Now().UnixMilli()
	// In progress: heard before it ends (P2).
	a, _ := rec.start(1001, nil, 5001, now)
	rec.say(a, tonePackets(t, toneNorth, 2000))
	p.wait("a call in progress", toneNorth, 500)
	b, _ := rec.start(1002, nil, 5001, now+500)
	rec.say(b, tonePackets(t, toneFG, 1000))
	rec.end(b, now+1500)
	rec.end(a, now+2000)
	p.wait("the overlapping call", toneFG, 900)
	if got := p.tones(); got[toneNorth] < 1900 || got[toneNorth] > 2200 {
		t.Errorf("heard %d ms of the first call, want its 2000", got[toneNorth])
	}
	p.mu.Lock()
	n := len(p.b)
	p.mu.Unlock()
	time.Sleep(time.Second)
	p.mu.Lock()
	more, err := len(p.b)-n, p.err
	p.mu.Unlock()
	if err != nil || more < 6000 || more > 10000 { // 8000 a second
		t.Errorf("a second of silence after the calls: %d bytes, %v", more, err)
	}
	// Once it's gone, what it held is too.
	p.stop()
	<-p.done
}

// A71: no stream plays a hidden or ignored talkgroup's call, nor one
// patched with one (R16, R32), whatever its set names; a patched public
// call is heard by a set naming either; and a set naming a hidden
// talkgroup is answered exactly as one naming a talkgroup nobody has.
func TestIntegrationA10Stream(t *testing.T) {
	e := newEnv(t)
	rec := e.liveRecorder(t)
	streams := map[string]*playing{}
	for _, set := range []string{"1003", "1004", "4711", "1001,1003", "1000-1010", fmt.Sprintf("%d.1003,%d.1001", e.sys, e.sys), "1002"} {
		streams[set] = e.play(t, "?set="+set, nil)
	}
	head := func(p *playing) string {
		h := p.resp.Header.Clone()
		h.Del("Date")
		return fmt.Sprint(p.resp.StatusCode, h)
	}
	for set, p := range streams {
		if head(p) != head(streams["4711"]) {
			t.Errorf("set %s is answered %s, an unknown talkgroup's %s", set, head(p), head(streams["4711"]))
		}
	}
	now := time.Now().UnixMilli()
	hidden := tonePackets(t, toneHidden, 800)
	hid, _ := rec.start(1003, nil, 5001, now)
	rec.say(hid, hidden)
	pat, _ := rec.start(1001, []int32{1003}, 5001, now)
	rec.say(pat, hidden)
	ign := rec.refused(1004, now)
	rec.say(ign, hidden)
	for _, id := range []cp.CallID{hid, pat, ign} {
		rec.end(id, now+800)
	}
	// A public patch of 1001 and 1002, after them all.
	pub, _ := rec.start(1001, []int32{1002}, 5001, now+900)
	rec.say(pub, tonePackets(t, toneNorth, 600))
	rec.end(pub, now+1500)
	for set, p := range streams {
		if set == "1003" || set == "1004" || set == "4711" {
			continue
		}
		p.wait("the public call, set "+set, toneNorth, 500)
	}
	time.Sleep(1500 * time.Millisecond) // past anything queued behind it
	for set, p := range streams {
		got := p.tones()
		if got[toneHidden] != 0 {
			t.Errorf("set %s played %d ms of a hidden call", set, got[toneHidden])
		}
		if set == "1003" || set == "1004" || set == "4711" {
			if len(got) != 0 {
				t.Errorf("set %s played %v", set, got)
			}
		}
	}
}

// A72: hiding a talkgroup silences its call on a stream within a second of
// sound (R31), and a delayed talkgroup's call plays only once its delay has
// passed, from its recording (R23).
func TestIntegrationA72Stream(t *testing.T) {
	e := newEnv(t)
	noon := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	e.clock.set(noon)
	rec := e.liveRecorder(t)
	p := e.play(t, "?set=1001,1002", nil)
	a, _ := rec.start(1001, nil, 5001, noon.UnixMilli())
	rec.say(a, tonePackets(t, toneNorth, 8000))
	p.wait("the call", toneNorth, 1000)
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/1001", e.sys), map[string]any{"state": "hidden"}, 200)
	was := p.tones()[toneNorth]
	time.Sleep(2500 * time.Millisecond)
	if got := p.tones()[toneNorth]; got > was+1100 {
		t.Errorf("%d ms of the call played after it was hidden", got-was)
	}

	e.mustAdmin(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/1002", e.sys), map[string]any{"delay_minutes": 5}, 200)
	start := noon.Add(-2 * time.Second).UnixMilli()
	d, _ := rec.start(1002, nil, 5001, start)
	ps := tonePackets(t, toneFG, 2000)
	rec.say(d, ps)
	rec.end(d, noon.UnixMilli())
	var ogg bytes.Buffer
	w, err := oggopus.NewWriter(&ogg, 1, 312, 8000)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ps {
		_ = w.WritePacket(x, 960)
	}
	if err := w.Close(uint64(960 * len(ps))); err != nil {
		t.Fatal(err)
	}
	m := recording(d, ogg.Bytes())
	m.Talkgroup, m.PatchedTalkgroups, m.StartTimeMS, m.StopTimeMS = 1002, []int32{}, start, noon.UnixMilli()
	m.Transmissions = []cp.RecordingTransmission{{Unit: 5001, OffsetMS: 0, DurationMS: 2000}}
	if code, resp := e.upload(t, rec.key, m, ogg.Bytes()); code != 201 && code != 200 {
		t.Fatalf("upload: %d %+v", code, resp)
	}
	e.clock.set(noon.Add(4*time.Minute + 59*time.Second))
	time.Sleep(1200 * time.Millisecond)
	if got := p.tones()[toneFG]; got != 0 {
		t.Errorf("%d ms of the delayed call before its time", got)
	}
	e.clock.set(noon.Add(5 * time.Minute))
	p.wait("the delayed call", toneFG, 1900)
}

// What a set may be: a share link's form, refused by its form alone.
func TestIntegrationStreamSets(t *testing.T) {
	e := newEnv(t)
	for _, q := range []string{"", "?set=", "?set=abc", "?set=1001,,1002", "?set=0", "?set=5-4", "?set=1-2147483647", "?set=.5", "?set=1.2.3", "?set=99999999999"} {
		code, body := e.get(t, public.StreamPath+q)
		if code != 400 || !strings.Contains(string(body), `"invalid_set"`) {
			t.Errorf("%q: %d %s", q, code, body)
		}
	}
	// A HEAD, which many speakers send first, starts nothing; a Range gets
	// the sound from now.
	r, _ := http.NewRequest("HEAD", e.srv.URL+public.StreamPath+"?set=1001", nil)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "audio/mpeg" {
		t.Errorf("HEAD: %d %v", resp.StatusCode, resp.Header)
	}
	for _, rg := range []string{"bytes=0-", "bytes=0-1", "bytes=1000-"} {
		p := e.play(t, "?set=1001", http.Header{"Range": {rg}})
		if p.resp.StatusCode != 200 || p.resp.Header.Get("Content-Range") != "" {
			t.Errorf("%s: %d %v", rg, p.resp.StatusCode, p.resp.Header)
		}
		p.stop()
	}
}

// A73: at the default limits one client's 5th stream is refused with 429
// and Retry-After, and with 16 open from 4 clients a new one is refused
// 503; open ones play on. A speaker that goes away gives its place back,
// as does one that stops reading, and a HEAD takes none.
func TestIntegrationA73Streams(t *testing.T) {
	e := newLimitedEnv(t, limits.Defaults())
	refused := func(what, addr string, status int, code string) {
		t.Helper()
		p := e.play(t, "?set=1001", remote(addr))
		<-p.done
		if p.resp.StatusCode != status || p.resp.Header.Get("Retry-After") != "30" || !strings.Contains(string(p.b), `"`+code+`"`) {
			t.Errorf("%s: %d %v %s, want %d %s", what, p.resp.StatusCode, p.resp.Header, p.b, status, code)
		}
	}
	var open []*playing
	for c := range 4 {
		for i := range 4 {
			p := e.play(t, "?set=1001", remote(fmt.Sprintf("198.51.%d.1:%d", 100+c, 6000+i)))
			if p.resp.StatusCode != 200 {
				t.Fatalf("stream %d of client %d: %d", i+1, c+1, p.resp.StatusCode)
			}
			open = append(open, p)
		}
		refused("a 5th", fmt.Sprintf("198.51.%d.1:7000", 100+c), 429, "too_many_streams")
	}
	refused("a 17th", "203.0.113.5:6000", 503, "streams_full")
	// Live listening has its own places.
	e.listenWith(t, []any{1001}, nil, remote("198.51.100.1:8000"))
	for i, p := range open {
		select {
		case <-p.done:
			t.Errorf("stream %d was dropped", i+1)
		default:
		}
	}
	open[0].stop()
	deadline := time.Now().Add(5 * time.Second)
	for {
		p := e.play(t, "?set=1001", remote("203.0.113.5:6001"))
		if p.resp.StatusCode == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no place after a speaker went away")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A speaker that stops reading without closing is let go, and so is every
// speaker as the server stops.
func TestIntegrationStreamStalls(t *testing.T) {
	e := newEnv(t)
	log := slog.New(slog.DiscardHandler)
	closing, stop := context.WithCancel(context.Background())
	defer stop()
	lim, err := limits.New(limits.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(server.New(e.st, log, server.WithLimits(lim, testAdmin{}), server.WithPublic(public.New(e.gate, log,
		public.WithStreamStall(time.Second), public.WithClosing(closing)))))
	srv.Config.ConnContext = public.ConnContext
	srv.Start()
	t.Cleanup(srv.Close)
	e.srv = srv

	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.(*net.TCPConn).SetReadBuffer(4 << 10)
	fmt.Fprintf(c, "GET %s?set=1001 HTTP/1.1\r\nHost: x\r\n\r\n", public.StreamPath)
	open := func(want int, within time.Duration, what string) {
		t.Helper()
		for deadline := time.Now().Add(within); lim.StreamsOpen() != want; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d streams open after %v, want %d", what, lim.StreamsOpen(), within, want)
			}
		}
	}
	open(1, 2*time.Second, "a speaker connects")
	open(0, 30*time.Second, "it reads nothing")

	p := e.play(t, "?set=1001", nil)
	open(1, 2*time.Second, "another")
	stop()
	open(0, 2*time.Second, "the server stops")
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
		t.Error("the stream goes on as the server stops")
	}
}
