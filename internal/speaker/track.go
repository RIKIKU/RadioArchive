// Package speaker turns the calls a listener hears into one continuous
// sound for a network speaker (SPEC.md R138-R141; ADR 0081): MP3 frames,
// one every 24 ms without end, holding the calls one after another and
// silence between them.
//
// Opus is turned into MP3 once per call however many streams play it: each
// live call has one track, which every stream that hears the call holds.
// A stream itself only picks which frames come next.
//
// The package knows nothing of talkgroups, sets or the gate. It's told
// only of calls the gate has already let this listener have
// (internal/public), and it holds no names.
package speaker

import (
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/pion/opus"

	"github.com/RIKIKU/RadioArchive/internal/mp3"
	"github.com/RIKIKU/RadioArchive/internal/oggopus"
)

// FrameTime is how long one frame plays.
const FrameTime = mp3.FrameSamples * time.Second / mp3.Rate // 24 ms

// FrameBytes is the size of one frame.
const FrameBytes = mp3.FrameBytes

const (
	// packetSamples is a 20 ms packet's at 48 kHz, and packetMax the
	// longest an Opus packet may be (120 ms).
	packetSamples = mp3.Rate / 50
	packetMax     = 6 * packetSamples
	// gapMax is the longest run of lost packets filled with silence;
	// after that the sound just goes on.
	gapMax = 10
	// idleFlush is how long without a packet before what the encoder still
	// holds is brought out: the radio has paused between transmissions.
	idleFlush = 200 * time.Millisecond
)

// silence is one frame of it.
var silence = new(mp3.Encoder).Encode(nil, make([]float32, mp3.FrameSamples))

// CallID is a call's ID, as a live frame carries it.
type CallID [16]byte

// transcoder turns one call's Opus packets into MP3 frames.
type transcoder struct {
	dec   opus.Decoder
	enc   mp3.Encoder
	pcm   []float32 // decoded, not yet a whole frame
	buf   []float32
	dirty bool // the encoder holds sound not yet brought out
}

func newTranscoder() (*transcoder, error) {
	d, err := opus.NewDecoderWithOutput(mp3.Rate, 1)
	if err != nil {
		return nil, err
	}
	return &transcoder{dec: d, buf: make([]float32, packetMax)}, nil
}

// packet appends the frames packet p completes to dst. A packet the
// decoder can't read is silence, as a lost one is. The decoder reads what
// recorders sent, so a panic in it costs that packet, not the server.
func (t *transcoder) packet(dst, p []byte) []byte {
	n, err := t.decode(p)
	if err != nil {
		return t.quiet(dst, 1)
	}
	t.pcm = append(t.pcm, t.buf[:n]...)
	t.dirty = true
	return t.drain(dst)
}

func (t *transcoder) decode(p []byte) (n int, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("opus: %v", r)
		}
	}()
	n, err = t.dec.DecodeToFloat32(p, t.buf)
	if err == nil && (n < 0 || n > len(t.buf)) {
		err = fmt.Errorf("opus: %d samples", n)
	}
	return n, err
}

// quiet appends n packets' worth of silence.
func (t *transcoder) quiet(dst []byte, n int) []byte {
	t.pcm = append(t.pcm, make([]float32, n*packetSamples)...)
	return t.drain(dst)
}

func (t *transcoder) drain(dst []byte) []byte {
	at := 0
	for ; len(t.pcm)-at >= mp3.FrameSamples; at += mp3.FrameSamples {
		dst = t.enc.Encode(dst, t.pcm[at:at+mp3.FrameSamples])
	}
	t.pcm = t.pcm[:copy(t.pcm, t.pcm[at:])]
	return dst
}

// flush brings out everything heard so far, and starts afresh: what's
// encoded next joins onto silence.
func (t *transcoder) flush(dst []byte) []byte {
	if !t.dirty {
		return dst
	}
	t.dirty = false
	if n := len(t.pcm); n > 0 {
		t.pcm = append(t.pcm, make([]float32, mp3.FrameSamples-n)...)
	}
	dst = t.drain(dst)
	for range mp3.Tail {
		dst = t.enc.Encode(dst, make([]float32, mp3.FrameSamples))
	}
	t.enc = mp3.Encoder{}
	return dst
}

// track is one live call's frames, shared by the streams that hear it.
type track struct {
	refs int // guarded by Tracks.mu

	mu     sync.Mutex
	t      *transcoder
	frames []byte // the latest, up to keep
	first  int    // how many frames were dropped before them
	seen   bool
	seq    uint32 // the last packet's
	at     time.Time
	ended  bool
}

// keep is how many of a live call's frames are held: a stream may start
// the call up to behindMax after its first, and keeps pace from there.
const keep = int((behindMax + 15*time.Second) / FrameTime)

// end is how many frames there have been. Called with mu held.
func (k *track) end() int { return k.first + len(k.frames)/FrameBytes }

// packet takes the call's packet seq. Every stream that hears the call
// hands over each one; the first to do so has it decoded.
func (k *track) packet(seq uint32, p []byte, now time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.ended || k.seen && int32(seq-k.seq) <= 0 {
		return
	}
	if lost := seq - k.seq - 1; k.seen && lost > 0 && lost <= gapMax {
		k.frames = k.t.quiet(k.frames, int(lost))
	}
	k.seen, k.seq, k.at = true, seq, now
	k.frames = k.t.packet(k.frames, p)
	// Dropped a quarter at a time, so a long call isn't copied at every
	// packet.
	if over := len(k.frames)/FrameBytes - keep; over > keep/4 {
		k.first += over
		k.frames = append(make([]byte, 0, (keep+keep/2)*FrameBytes), k.frames[over*FrameBytes:]...)
	}
}

func (k *track) finish() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.ended {
		k.frames = k.t.flush(k.frames)
		k.ended = true
	}
}

// rest brings out what the encoder holds once the radio has paused, so the
// last of a transmission isn't held back until the next. Called with mu
// held.
func (k *track) rest(now time.Time) {
	if !k.ended && now.Sub(k.at) >= idleFlush {
		k.frames = k.t.flush(k.frames)
	}
}

// read appends up to n frames from frame at to dst, and says how many,
// where that leaves the stream, and whether that's the end of the call.
func (k *track) read(dst []byte, at, n int, now time.Time) (out []byte, got, next int, over bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.rest(now)
	at = max(at, k.first)
	got = min(n, k.end()-at)
	from := (at - k.first) * FrameBytes
	dst = append(dst, k.frames[from:from+got*FrameBytes]...)
	at += got
	return dst, got, at, k.ended && at >= k.end()
}

// ready is how many frames wait from frame at, and whether they're all of
// what's been said so far: the call has ended, or paused.
func (k *track) ready(at int, now time.Time) (n int, whole bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.rest(now)
	return k.end() - max(at, k.first), k.ended || !k.t.dirty
}

// Tracks are the live calls being played to speakers.
type Tracks struct {
	log *slog.Logger
	now func() time.Time
	mu  sync.Mutex
	m   map[CallID]*track
}

// New returns no tracks yet: each is made when the first stream hears its
// call, and gone when the last has let it go.
func New(log *slog.Logger) *Tracks {
	return &Tracks{log: log, now: time.Now, m: map[CallID]*track{}}
}

// Open is how many live calls have a track.
func (ts *Tracks) Open() int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return len(ts.m)
}

func (ts *Tracks) hold(id CallID) (*track, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	k := ts.m[id]
	if k == nil {
		t, err := newTranscoder()
		if err != nil {
			return nil, err
		}
		k = &track{t: t, at: ts.now()}
		ts.m[id] = k
	}
	k.refs++
	return k, nil
}

func (ts *Tracks) release(id CallID, k *track) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if k.refs--; k.refs == 0 && ts.m[id] == k {
		delete(ts.m, id)
	}
}

// recording is a finished call played from its file (a delayed talkgroup's,
// R23), turned into MP3 as it plays, so a long one is never held whole.
type recording struct {
	f    io.ReadCloser
	r    *oggopus.Reader
	t    *transcoder
	out  []byte
	done bool
}

func newRecording(f io.ReadCloser) (*recording, error) {
	t, err := newTranscoder()
	if err != nil {
		return nil, err
	}
	return &recording{f: f, r: oggopus.NewReader(f), t: t}, nil
}

// read appends up to n frames to dst, and says whether that's the last.
func (c *recording) read(dst []byte, n int) (out []byte, got int, over bool) {
	for !c.done && len(c.out) < n*FrameBytes {
		p, err := c.r.Packet()
		if err != nil {
			c.out = c.t.flush(c.out)
			c.done = true
			break
		}
		c.out = c.t.packet(c.out, p)
	}
	got = min(n, len(c.out)/FrameBytes)
	dst = append(dst, c.out[:got*FrameBytes]...)
	c.out = c.out[:copy(c.out, c.out[got*FrameBytes:])]
	return dst, got, c.done && len(c.out) == 0
}
