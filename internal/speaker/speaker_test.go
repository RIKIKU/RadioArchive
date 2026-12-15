//go:build cgo

// The tests encode with libopus, as the recorder client does, so what's
// decoded here is what recorders send.

package speaker

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	gomp3 "github.com/hajimehoshi/go-mp3"

	"github.com/RIKIKU/RadioArchive/internal/oggopus"
	"github.com/RIKIKU/RadioArchive/internal/opus"
)

// tone is ms of a tone as the recorder client's packets: each call's is
// its own, so what's heard says which call it is.
func tone(t testing.TB, hz float64, ms int) [][]byte {
	t.Helper()
	enc, err := opus.NewEncoder(8000)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	var out [][]byte
	n := 0
	for range ms / opus.FrameMS {
		pcm := make([]int16, enc.FrameSamples())
		for i := range pcm {
			pcm[i] = int16(12000 * math.Sin(2*math.Pi*hz*float64(n)/8000))
			n++
		}
		p, err := enc.Encode(pcm)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, bytes.Clone(p))
	}
	return out
}

// Tones the tests tell apart, and what each is heard as.
var tones = map[float64]byte{440: 'a', 800: 'b', 1300: 'c', 2100: 'd'}

// heard says what's in a stream, a letter or '.' for every 48 ms, by a
// decoder that isn't ours.
func heard(t testing.TB, b []byte) string {
	t.Helper()
	d, err := gomp3.NewDecoder(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(d)
	if err != nil {
		t.Fatal(err)
	}
	const win = 2 * 1152
	var out []byte
	for ; len(raw) >= win*4; raw = raw[win*4:] {
		best, c := 0.02, byte('.')
		for hz, letter := range tones {
			var re, im float64
			for i := range win {
				v := float64(int16(binary.LittleEndian.Uint16(raw[i*4:]))) / 32768
				s, k := math.Sincos(2 * math.Pi * hz * float64(i) / 48000)
				re, im = re+v*k, im+v*s
			}
			if a := math.Hypot(re, im) / win; a > best {
				best, c = a, letter
			}
		}
		out = append(out, c)
	}
	return string(out)
}

// runs is heard, run lengths dropped and each letter kept only if it lasts
// 3 windows: "a.b" for a, silence, b.
func runs(s string) string {
	var out []byte
	for i := 0; i < len(s); {
		j := i
		for j < len(s) && s[j] == s[i] {
			j++
		}
		if j-i >= 3 && (len(out) == 0 || out[len(out)-1] != s[i]) {
			out = append(out, s[i])
		}
		i = j
	}
	return string(out)
}

func id(n byte) CallID { return CallID{n} }

// bench is a stream on a clock of its own.
type bench struct {
	t   testing.TB
	ts  *Tracks
	at  time.Time
	s   *Stream
	out []byte
	// live are calls whose packets still come, one each 20 ms.
	live map[CallID]*feed
}

type feed struct {
	p    [][]byte
	seq  int
	keep bool // its end never comes
}

func newBench(t testing.TB) *bench {
	b := &bench{t: t, ts: New(slog.New(slog.DiscardHandler)), at: time.Unix(1_800_000_000, 0), live: map[CallID]*feed{}}
	b.ts.now = func() time.Time { return b.at }
	b.s = b.ts.Stream(func(CallID) (io.ReadCloser, error) { return nil, errors.New("none") })
	return b
}

func (b *bench) call(n byte, priority bool, p [][]byte) {
	b.s.Started(id(n), priority)
	b.live[id(n)] = &feed{p: p}
}

// run lets d go by, 20 ms at a time: packets come, and the stream is read
// as the server reads it.
func (b *bench) run(d time.Duration) {
	due := time.Duration(0)
	for range d / (20 * time.Millisecond) {
		b.at = b.at.Add(20 * time.Millisecond)
		due += 20 * time.Millisecond
		for c, f := range b.live {
			if f.seq < len(f.p) {
				b.s.Packet(c, uint32(f.seq), f.p[f.seq])
				f.seq++
			} else if !f.keep {
				b.s.Ended(c)
				delete(b.live, c)
			}
		}
		if due >= 120*time.Millisecond {
			b.out = b.s.Read(b.out, 5)
			due -= 120 * time.Millisecond
		}
	}
}

func (b *bench) want(want string) {
	b.t.Helper()
	all := heard(b.t, b.out)
	if got := runs(all); got != want {
		b.t.Errorf("heard %q, want %q:\n%s", got, want, all)
	}
}

// A call is heard, whole and once, under a second behind, with silence
// around it.
func TestOneCall(t *testing.T) {
	b := newBench(t)
	b.run(time.Second)
	b.call(1, false, tone(t, 440, 3000))
	b.run(5 * time.Second)
	b.want(".a.")
	all := heard(t, b.out)
	n := bytes.Count([]byte(all), []byte("a"))
	if n < 58 || n > 66 { // 3 s of 48 ms windows is 62.5
		t.Errorf("heard %d windows of the call, want about 62:\n%s", n, all)
	}
	if first := bytes.IndexByte([]byte(all), 'a'); first*48 > 1000+700 {
		t.Errorf("heard first at %d ms, the call started at 1000", first*48)
	}
	if b.ts.Open() != 0 || len(b.s.calls) != 0 {
		t.Errorf("%d tracks and %d calls held once it's played", b.ts.Open(), len(b.s.calls))
	}
}

// Calls that overlap play one after another, in order, the priority one
// ahead of those waiting but never cutting off the one playing (R43).
func TestOverlapAndPriority(t *testing.T) {
	b := newBench(t)
	b.call(1, false, tone(t, 440, 3000))
	b.run(500 * time.Millisecond)
	b.call(2, false, tone(t, 800, 1000))
	b.run(500 * time.Millisecond)
	b.call(3, true, tone(t, 1300, 1000))
	b.run(8 * time.Second)
	b.want(".a.c.b.")
}

// A finished call whose turn comes over a minute after it started is
// skipped; one still going is joined where it is (R140).
func TestTooFarBehind(t *testing.T) {
	b := newBench(t)
	b.call(1, false, tone(t, 440, 62_000))
	b.run(100 * time.Millisecond)
	b.call(2, false, tone(t, 800, 2000))
	long := append(tone(t, 1300, 60_000), tone(t, 2100, 5000)...)
	b.run(100 * time.Millisecond)
	b.call(3, false, long)
	b.run(30 * time.Second)
	b.call(4, false, tone(t, 800, 1000)) // 35 s behind at its turn: played
	b.run(60 * time.Second)
	b.want(".a.d.b.")
}

// A pause within a call is silence, its last word isn't held back, and a
// call that says nothing for long lets a waiting one in.
func TestPauses(t *testing.T) {
	b := newBench(t)
	b.call(1, false, tone(t, 440, 1000))
	f := b.live[id(1)]
	f.keep = true
	b.run(3 * time.Second)
	f.p = append(f.p, tone(t, 800, 1000)...)
	b.run(3 * time.Second)
	b.want(".a.b.")
	if n := bytes.Count([]byte(heard(t, b.out)), []byte("a")); n < 19 { // 1 s is 20.8
		t.Errorf("only %d windows of the first transmission", n)
	}
	b.out = nil
	b.call(2, false, tone(t, 1300, 1000))
	b.run(8 * time.Second)
	b.want(".c.")
}

// A withdrawn call stops at once, and a queued one never plays (R31).
func TestWithdrawn(t *testing.T) {
	b := newBench(t)
	b.call(1, false, tone(t, 440, 5000))
	b.call(2, false, tone(t, 800, 1000))
	b.call(3, false, tone(t, 1300, 1000))
	b.run(1800 * time.Millisecond)
	was := len(b.out)
	b.s.Withdrawn(id(1))
	b.s.Withdrawn(id(2))
	b.run(4 * time.Second)
	if got := heard(t, b.out[was:]); bytes.ContainsAny([]byte(got[2:]), "ab") {
		t.Errorf("a withdrawn call is still heard: %s", got)
	}
	b.want(".a.c.")
	if n := b.ts.Open(); n != 0 {
		t.Errorf("%d tracks left", n)
	}
}

// Two streams that hear a call share one track, decoded once, whoever
// hands over each packet; one that joins late hears it from then on.
func TestSharedTrack(t *testing.T) {
	b := newBench(t)
	other := b.ts.Stream(nil)
	p := append(tone(t, 440, 4000), tone(t, 800, 3000)...)
	b.call(1, false, p)
	b.run(200 * time.Millisecond)
	other.Started(id(1), false) // at once: from its start
	if other.calls[id(1)].pos != 0 {
		t.Error("a stream a moment later missed the call's start")
	}
	for i := range 10 {
		other.Packet(id(1), uint32(i), p[i]) // already taken
	}
	b.run(4300 * time.Millisecond)
	late := b.ts.Stream(nil)
	late.Started(id(1), false)
	if b.ts.Open() != 1 {
		t.Errorf("%d tracks for one call", b.ts.Open())
	}
	b.run(5 * time.Second)
	b.want(".ab.")
	if k := other.calls[id(1)].k; k.end() > 7000/24+8 {
		t.Errorf("%d frames of a 7 s call: packets were decoded twice", k.end())
	}
	late.Ended(id(1))
	if got := runs(heard(t, late.Read(nil, 100))); got != "b" && got != ".b" {
		t.Errorf("the late stream heard %q", got)
	}
	other.Close()
	late.Close()
	if b.ts.Open() != 0 {
		t.Errorf("%d tracks left once every stream has gone", b.ts.Open())
	}
}

// A delayed talkgroup's call plays from its recording, and one that can't
// be opened any more is passed over.
func TestDelayedCall(t *testing.T) {
	var ogg bytes.Buffer
	w, err := oggopus.NewWriter(&ogg, 1, 312, 8000)
	if err != nil {
		t.Fatal(err)
	}
	ps := tone(t, 1300, 2000)
	for _, p := range ps {
		if err := w.WritePacket(p, 960); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(uint64(len(ps) * 960)); err != nil {
		t.Fatal(err)
	}
	b := newBench(t)
	opened := 0
	b.s = b.ts.Stream(func(c CallID) (io.ReadCloser, error) {
		opened++
		if c != id(2) {
			return nil, errors.New("not available")
		}
		return io.NopCloser(bytes.NewReader(ogg.Bytes())), nil
	})
	b.s.Delayed(id(1), false)
	b.s.Delayed(id(2), false)
	b.run(4 * time.Second)
	b.want(".c.")
	if opened != 2 || len(b.s.calls) != 0 {
		t.Errorf("opened %d, %d calls held", opened, len(b.s.calls))
	}
}

// Packets that aren't Opus, and lost ones, are silence, never a crash.
func TestBadPackets(t *testing.T) {
	b := newBench(t)
	b.s.Started(id(1), false)
	for i := range 2000 {
		p := make([]byte, i%60)
		for j := range p {
			p[j] = byte(i*31 + j*j*7)
		}
		b.s.Packet(id(1), uint32(i*3), p)
	}
	b.s.Ended(id(1))
	out := b.s.Read(nil, 500)
	if len(out) != 500*FrameBytes {
		t.Errorf("%d bytes for 500 frames", len(out))
	}
}

// A long call's track holds no more than it needs.
func TestTrackBounded(t *testing.T) {
	b := newBench(t)
	b.s.Started(id(1), false)
	p := tone(t, 440, 1000)
	for i := range 50 * 60 * 10 { // 10 minutes
		b.s.Packet(id(1), uint32(i), p[i%len(p)])
	}
	k := b.s.calls[id(1)].k
	if n, most := len(k.frames), (keep+keep/4+2)*FrameBytes; n > most {
		t.Errorf("%d bytes held of a 10 minute call, want at most %d", n, most)
	}
}

// BenchmarkCall is a second of one call made MP3: every stream that hears
// it shares the cost.
func BenchmarkCall(b *testing.B) {
	p := tone(b, 440, 1000)
	tc, err := newTranscoder()
	if err != nil {
		b.Fatal(err)
	}
	var out []byte
	for b.Loop() {
		out = out[:0]
		for _, x := range p {
			out = tc.packet(out, x)
		}
	}
}

// BenchmarkStream is a second of one stream, apart from its calls.
func BenchmarkStream(b *testing.B) {
	s := New(slog.New(slog.DiscardHandler)).Stream(nil)
	var out []byte
	for b.Loop() {
		out = s.Read(out[:0], int(time.Second/FrameTime))
	}
}
