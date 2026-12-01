package server

import (
	"sync"
	"time"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
	"github.com/RIKIKU/RadioArchive/internal/gate"
)

// callActivity is, per recorder, when each call started on its live
// connection was last heard of (its call_start, frames and transmissions),
// and how many calls it has started: radioarchive_recorder_calls_active
// and radioarchive_recorder_calls_started_total (ADR 0067). Refused calls
// count, because the recorder decodes them all the same.
//
// A call stops counting at its call_end, or once nothing has been heard
// of it for gate.LiveIdle, the rule the live feed ends a call by when its
// end was lost (ADR 0002: the client ends a call's live audio after 30 s
// without packets, and may send no call_end). So a lost end can't leave
// the gauge climbing.
//
// It's kept by recorder, not by socket, so the call_starts a client
// resends after reconnecting aren't counted as new calls.
type callActivity struct {
	mu      sync.Mutex
	seen    map[int64]map[cp.CallID]time.Time // by recorder ID
	started map[int64]uint64                  // by recorder ID, since the API started
}

func newCallActivity() *callActivity {
	return &callActivity{seen: map[int64]map[cp.CallID]time.Time{}, started: map[int64]uint64{}}
}

// start notes a call_start. A call the recorder already has in progress
// (resent after a reconnect) isn't counted again.
func (a *callActivity) start(rec int64, id cp.CallID, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	calls := a.seen[rec]
	if calls == nil {
		calls = map[cp.CallID]time.Time{}
		a.seen[rec] = calls
	}
	prune(calls, now)
	if _, ok := calls[id]; !ok {
		a.started[rec]++
	}
	calls[id] = now
}

// heard notes a frame or transmission of a call in progress.
func (a *callActivity) heard(rec int64, id cp.CallID, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if calls := a.seen[rec]; calls != nil {
		if _, ok := calls[id]; ok {
			calls[id] = now
		}
	}
}

// ended notes a call_end, withdrawn or not.
func (a *callActivity) ended(rec int64, id cp.CallID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.seen[rec], id)
}

// counts returns, by recorder, the calls in progress now and the calls
// started, forgetting calls not heard of for gate.LiveIdle.
func (a *callActivity) counts(now time.Time) (active map[int64]int, started map[int64]uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	active = make(map[int64]int, len(a.seen))
	for rec, calls := range a.seen {
		prune(calls, now)
		active[rec] = len(calls)
	}
	started = make(map[int64]uint64, len(a.started))
	for rec, n := range a.started {
		started[rec] = n
	}
	return active, started
}

func prune(calls map[cp.CallID]time.Time, now time.Time) {
	for id, at := range calls {
		if now.Sub(at) > gate.LiveIdle {
			delete(calls, id)
		}
	}
}
