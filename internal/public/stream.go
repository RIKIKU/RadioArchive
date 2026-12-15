package public

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/gate"
	"github.com/RIKIKU/RadioArchive/internal/speaker"
)

// The speaker stream (SPEC.md R138-R141; ADR 0081): a listening set as one
// MP3 that never ends, for speakers that fetch a URL by themselves. Its
// listener is like any other, signed out: it subscribes to the gate's live
// feed with the set in the URL, so it hears exactly what the gate lets that
// set hear, and the gate's withdrawals silence it (R31).

// StreamPath is a listening set as one sound. ".mp3" is for players that go
// by a URL's ending.
const StreamPath = "/api/v1/stream.mp3"

// StreamSetParam is its listening set, as a share link's (ADR 0008).
const StreamSetParam = "set"

const (
	// StreamLead is how much silence a stream starts with, at once, so a
	// speaker has something in hand against its network's hiccups. It's
	// also how much later the speaker then is.
	StreamLead = 2 * time.Second
	// streamEvery is how often frames are written: 5 at a time.
	streamEvery = 5 * speaker.FrameTime
	// streamWriteTimeout ends a stream whose speaker takes nothing for
	// this long.
	streamWriteTimeout = 10 * time.Second
	// streamSendBuffer is what the system may hold for a speaker, about
	// 4 s of sound. Left to itself it holds minutes of so thin a stream,
	// and a write that never waits never times out.
	streamSendBuffer = 32 << 10
	// streamOpenTimeout bounds opening a delayed call's recording.
	streamOpenTimeout = 2 * time.Second
)

type connKey struct{}

// ConnContext is for the http.Server's field of that name: it lets a stream
// bound what the system holds for a speaker that has stopped taking it.
func ConnContext(ctx context.Context, c net.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, c)
}

// errSet is a set that isn't in a share link's form. It says nothing of
// which talkgroups exist: that's never looked at.
var errSet = errors.New("the set must be talkgroup IDs as a share link has them, like 1001,1002p,1010-1015")

// StreamSet is a stream's listening set, and those of it marked priority.
type StreamSet struct {
	Set      gate.ListeningSet
	Priority gate.ListeningSet
}

// ParseStreamSet reads a set in a share link's form (ADR 0008):
// "1001,1002p,1010-1015,2.1001", decimal talkgroup IDs and ranges of them,
// a system's before a dot, "p" after a priority one. Unlike the page, which
// leaves out what it can't read, it refuses it: a speaker can't say that
// half a link is missing.
func ParseStreamSet(s string) (StreamSet, error) {
	none := func() gate.ListeningSet { return gate.ListeningSet{InSystem: map[int64][]int32{}} }
	out := StreamSet{Set: none(), Priority: none()}
	n := 0
	for part := range strings.SplitSeq(s, ",") {
		item, priority := strings.CutSuffix(strings.TrimSpace(part), "p")
		var system int64
		if sys, rest, ok := strings.Cut(item, "."); ok {
			v, err := strconv.ParseUint(sys, 10, 53)
			if err != nil || v == 0 {
				return StreamSet{}, errSet
			}
			system, item = int64(v), rest
		}
		from, to, ranged := strings.Cut(item, "-")
		a, err := strconv.ParseUint(from, 10, 31)
		b := a
		if err == nil && ranged {
			b, err = strconv.ParseUint(to, 10, 31)
		}
		if err != nil || a == 0 || b < a {
			return StreamSet{}, errSet
		}
		if n += int(b - a + 1); n > MaxListeningSet {
			return StreamSet{}, fmt.Errorf("at most %d talkgroups", MaxListeningSet)
		}
		for id := a; id <= b; id++ {
			into := []*gate.ListeningSet{&out.Set}
			if priority {
				into = append(into, &out.Priority)
			}
			for _, l := range into {
				if system == 0 {
					l.Any = append(l.Any, int32(id))
				} else {
					l.InSystem[system] = append(l.InSystem[system], int32(id))
				}
			}
		}
	}
	return out, nil
}

func (a *API) stream(w http.ResponseWriter, r *http.Request) {
	set, err := ParseStreamSet(r.URL.Query().Get(StreamSetParam))
	if err != nil {
		msg := err.Error()
		writeJSON(w, http.StatusBadRequest, apiError{Code: "invalid_set", Message: strings.ToUpper(msg[:1]) + msg[1:] + "."})
		return
	}
	h := w.Header()
	h.Set("Content-Type", "audio/mpeg")
	h.Set("Cache-Control", "no-store")
	// A live sound has no length and no middle: a Range is answered with
	// the sound from now, as internet radio does (ADR 0081).
	h.Set("Accept-Ranges", "none")
	// nginx in front sends it as it comes, whatever its own settings.
	h.Set("X-Accel-Buffering", "no")
	if r.Method == http.MethodHead {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(a.closing, cancel)()
	if c, ok := ctx.Value(connKey{}).(interface{ SetWriteBuffer(int) error }); ok {
		_ = c.SetWriteBuffer(streamSendBuffer)
	}

	s := a.speakers.Stream(func(id speaker.CallID) (io.ReadCloser, error) {
		octx, done := context.WithTimeout(ctx, streamOpenTimeout)
		defer done()
		rec, err := a.g.Recording(octx, callIDString(id))
		if err != nil {
			return nil, err
		}
		return struct {
			io.Reader
			io.Closer
		}{io.NewSectionReader(rec, 0, 1<<62), rec}, nil
	})
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		a.hear(ctx, set, s)
	}()
	defer func() { // the listener's end first: nothing is told to s after Close
		cancel()
		<-heard
		s.Close()
	}()

	rc := http.NewResponseController(w)
	write := func(b []byte) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(a.streamStall))
		if _, err := w.Write(b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	tick := time.NewTicker(streamEvery)
	defer tick.Stop()
	start, sent := time.Now(), 0
	var b []byte
	for {
		// What's due by the clock, not by the ticks, so a late tick is
		// made up and the stream keeps time for days.
		due := int((time.Since(start) + StreamLead) / speaker.FrameTime)
		if n := due - sent; n > 0 {
			b = s.Read(b[:0], n)
			if !write(b) {
				return
			}
			sent = due
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// hear tells s of every call the gate sends a listener with set, until ctx
// ends. The gate drops a listener too far behind, which s never should be;
// it picks up from its last event, as a browser does (R37).
func (a *API) hear(ctx context.Context, set StreamSet, s *speaker.Stream) {
	var last *int64
	for ctx.Err() == nil {
		sub := a.g.Live().Subscribe()
		sub.Listen(set.Set, last)
	one:
		for {
			select {
			case <-ctx.Done():
				break one
			case <-sub.Done():
				break one
			case m := <-sub.Messages():
				if m.Binary {
					if len(m.Data) > gate.LiveFrameHeader && m.Data[0] == gate.KindLiveFrame {
						seq := uint32(m.Data[20]) | uint32(m.Data[21])<<8 | uint32(m.Data[22])<<16 | uint32(m.Data[23])<<24
						s.Packet(speaker.CallID(m.Data[4:20]), seq, m.Data[gate.LiveFrameHeader:])
					}
					continue
				}
				if id := tell(s, set.Priority, m.Data); id > 0 {
					last = &id
				}
			}
		}
		sub.Close()
	}
}

// tell passes one of the feed's events on to s, and returns its event ID.
func tell(s *speaker.Stream, priority gate.ListeningSet, msg []byte) int64 {
	var e struct {
		Type    string `json:"type"`
		EventID int64  `json:"event_id"`
		CallID  string `json:"call_id"`
		System  *struct {
			ID int64 `json:"id"`
		} `json:"system"`
		Talkgroup struct {
			ID int32 `json:"id"`
		} `json:"talkgroup"`
		Patched []int32 `json:"patched_talkgroups"`
	}
	if json.Unmarshal(msg, &e) != nil {
		return 0
	}
	id, ok := callIDOf(e.CallID)
	if !ok {
		return 0 // a notice, or an answer to the set
	}
	marked := func() bool {
		var system int64
		if e.System != nil {
			system = e.System.ID
		}
		return names(priority, system, e.Talkgroup.ID, e.Patched)
	}
	switch e.Type {
	case gate.TypeCallStart:
		s.Started(id, marked())
	case gate.TypeCallDelayed:
		s.Delayed(id, marked())
	case gate.TypeCallEnd:
		s.Ended(id)
	case gate.TypeCallWithdrawn:
		s.Withdrawn(id)
	}
	return e.EventID
}

// names says whether set names any talkgroup of a call's patch (R16). The
// feed names a call's system only when there are several; with one, every
// system's entries are its.
func names(set gate.ListeningSet, system int64, tg int32, patched []int32) bool {
	has := func(ids []int32) bool {
		for _, id := range ids {
			if id == tg {
				return true
			}
			for _, p := range patched {
				if id == p {
					return true
				}
			}
		}
		return false
	}
	if has(set.Any) {
		return true
	}
	for sys, ids := range set.InSystem {
		if (system == 0 || sys == system) && has(ids) {
			return true
		}
	}
	return false
}

func callIDOf(s string) (id speaker.CallID, ok bool) {
	c, ok := gate.ParseCallID(s)
	if !ok {
		return id, false
	}
	b, err := hex.DecodeString(strings.ReplaceAll(c, "-", ""))
	if err != nil {
		return id, false
	}
	copy(id[:], b)
	return id, true
}

func callIDString(id speaker.CallID) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:])
}
