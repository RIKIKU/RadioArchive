package speaker

import (
	"io"
	"sync"
	"time"
)

const (
	// behindMax is how far behind live a stream may fall (R140): a call
	// whose turn comes later than this after it started is skipped, or,
	// still going, joined where it is now.
	behindMax = time.Minute
	// jitter is how much of a live call is in hand before it plays, and
	// again after a pause in it: the recorder sends voice in bursts of a
	// few packets.
	jitter = 400 * time.Millisecond
	// between is the silence between two calls, so they're heard as two.
	between = 480 * time.Millisecond
	// pausedMax is how long a live call may say nothing while others wait:
	// its end may never come (gate.LiveIdle is a minute).
	pausedMax = 5 * time.Second
	// joinSlack is how soon after a call's first sound a stream still
	// plays it from its start: the streams hear of it one after another.
	joinSlack = 2 * time.Second
	// queueMax bounds the calls waiting for one stream.
	queueMax = 500
)

// item is one call a stream has been told of.
type item struct {
	id       CallID
	priority bool
	at       time.Time // when it arrived here
	ended    bool
	k        *track // a live call's
	pos      int    // the next frame of k
	file     bool   // a finished call, played from its recording
	rec      *recording
	heard    time.Time // when it last had something to play
	filling  bool      // waiting for jitter's worth
	since    time.Time // when the first of that came
}

// Stream is one speaker's: the calls it hears, in the order it plays them.
// What it hears comes from one goroutine and Read is called by another.
type Stream struct {
	ts   *Tracks
	open func(CallID) (io.ReadCloser, error)

	mu    sync.Mutex
	queue []*item // the priority calls, then the rest, each in order of arrival
	cur   *item
	gap   int // frames of silence still due before the next call
	calls map[CallID]*item
}

// Stream starts one. open opens a finished call's recording when its turn
// comes, or fails if the listener may no longer have it.
func (ts *Tracks) Stream(open func(CallID) (io.ReadCloser, error)) *Stream {
	return &Stream{ts: ts, open: open, calls: map[CallID]*item{}}
}

// Started is a live call's start, or a call already going as the stream
// starts, heard from here on.
func (s *Stream) Started(id CallID, priority bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.calls[id] != nil || len(s.queue) >= queueMax {
		return
	}
	k, err := s.ts.hold(id)
	if err != nil {
		s.ts.log.Error("a speaker's call can't be decoded", "error", err)
		return
	}
	it := &item{id: id, priority: priority, k: k}
	// Another stream may have had it for a while.
	if n, _ := k.ready(0, s.ts.now()); n > int(joinSlack/FrameTime) {
		it.pos = n
	}
	s.add(it)
}

// Delayed is a finished call, let out now (R23).
func (s *Stream) Delayed(id CallID, priority bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.calls[id] != nil || len(s.queue) >= queueMax {
		return
	}
	s.add(&item{id: id, priority: priority, file: true, ended: true})
}

// add queues it, a priority call ahead of the others (R43). Called with mu
// held.
func (s *Stream) add(it *item) {
	it.at = s.ts.now()
	it.heard = it.at
	s.calls[it.id] = it
	s.skipLate()
	i := len(s.queue)
	if it.priority {
		for i = 0; i < len(s.queue) && s.queue[i].priority; i++ {
		}
	}
	s.queue = append(s.queue, nil)
	copy(s.queue[i+1:], s.queue[i:])
	s.queue[i] = it
}

// Packet is one of a live call's Opus packets.
func (s *Stream) Packet(id CallID, seq uint32, p []byte) {
	s.mu.Lock()
	it := s.calls[id]
	s.mu.Unlock()
	if it != nil && it.k != nil {
		it.k.packet(seq, p, s.ts.now())
	}
}

// Ended is a live call's end.
func (s *Stream) Ended(id CallID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if it := s.calls[id]; it != nil && it.k != nil {
		it.k.finish()
		it.ended = true
	}
}

// Withdrawn is a call the listener may no longer have (R31): it stops at
// once, or never plays.
func (s *Stream) Withdrawn(id CallID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.calls[id]
	if it == nil {
		return
	}
	if it == s.cur {
		s.cur = nil
		s.gap = int(between / FrameTime)
	}
	for i, q := range s.queue {
		if q == it {
			s.queue = append(s.queue[:i:i], s.queue[i+1:]...)
			break
		}
	}
	s.drop(it)
}

// drop lets a call go. Called with mu held.
func (s *Stream) drop(it *item) {
	delete(s.calls, it.id)
	if it.k != nil {
		s.ts.release(it.id, it.k)
	}
	if it.rec != nil {
		_ = it.rec.f.Close()
	}
}

// skipLate lets go of the finished calls that have waited too long. Called
// with mu held.
func (s *Stream) skipLate() {
	now := s.ts.now()
	keep := s.queue[:0]
	for _, it := range s.queue {
		if it.ended && now.Sub(it.at) > behindMax {
			s.drop(it)
			continue
		}
		keep = append(keep, it)
	}
	clear(s.queue[len(keep):])
	s.queue = keep
}

// next takes the call to play now, if any. Called with mu held.
func (s *Stream) next() {
	s.skipLate()
	if len(s.queue) == 0 {
		return
	}
	it := s.queue[0]
	s.queue = append(s.queue[:0:0], s.queue[1:]...)
	now := s.ts.now()
	if it.file {
		f, err := s.open(it.id)
		if err == nil {
			it.rec, err = newRecording(f)
			if err != nil {
				_ = f.Close()
			}
		}
		if err != nil { // gone, or hidden meanwhile: without a word
			s.drop(it)
			return
		}
	} else if now.Sub(it.at) > behindMax {
		n, _ := it.k.ready(0, s.ts.now())
		it.pos = n // still going: live from here
	}
	it.filling, it.since, it.heard = true, time.Time{}, now
	s.cur = it
}

// Read appends the next n frames to dst: of the call playing, or silence.
func (s *Stream) Read(dst []byte, n int) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	for n > 0 {
		if s.gap > 0 {
			s.gap--
			n--
			dst = append(dst, silence...)
			continue
		}
		if s.cur == nil {
			s.next()
		}
		it := s.cur
		if it == nil {
			for ; n > 0; n-- {
				dst = append(dst, silence...)
			}
			return dst
		}
		var got int
		var over bool
		now := s.ts.now()
		if it.rec != nil {
			dst, got, over = it.rec.read(dst, n)
		} else {
			if it.filling {
				have, whole := it.k.ready(it.pos, now)
				if have > 0 && it.since.IsZero() {
					it.since = now
				}
				it.filling = !whole && have < int(jitter/FrameTime) && (have == 0 || now.Sub(it.since) < 2*jitter)
			}
			if !it.filling {
				dst, got, it.pos, over = it.k.read(dst, it.pos, n, now)
			}
			if got > 0 {
				it.heard = now
			}
		}
		n -= got
		if over || got == 0 && len(s.queue) > 0 && now.Sub(it.heard) > pausedMax {
			s.cur, s.gap = nil, int(between/FrameTime)
			s.drop(it)
			continue
		}
		if n > 0 { // the call has nothing more yet
			if !it.filling {
				it.filling, it.since = true, time.Time{}
			}
			n--
			dst = append(dst, silence...)
		}
	}
	return dst
}

// Close lets every call go.
func (s *Stream) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range s.calls {
		s.drop(it)
	}
	s.queue, s.cur = nil, nil
}
