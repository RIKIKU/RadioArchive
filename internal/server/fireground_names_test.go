package server_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/gate"
	"github.com/RIKIKU/RadioArchive/internal/public"
)

// TestIntegrationFiregroundNamesA62 is SPEC.md A62 (R130; ADR 0076): a
// talkgroup with a fireground channel number its name lacks is shown with
// the number, "FGD 41" for a name of just "Fireground", wherever listeners
// see its name: the catalogue, the fireground lookups, search, the call
// details, recent calls and the live feed. Search still finds it by
// "Fireground" and by the number. The admin API keeps the stored name and
// gives the shown one beside it. Made-up talkgroups only.
func TestIntegrationFiregroundNamesA62(t *testing.T) {
	e := newEnv(t)
	rec := e.liveRecorder(t)
	tg := func(id int) string { return fmt.Sprintf("/systems/%d/talkgroups/%d", e.sys, id) }
	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"name": "Fireground"}, 200)
	e.mustAdmin(t, "PUT", tg(1005), map[string]any{"tag": "fireground", "name": "Strike Team", "fireground_channel": 540}, 201)
	e.mustAdmin(t, "PUT", tg(1006), map[string]any{"tag": "fireground", "name": "Fireground 77", "fireground_channel": 77}, 201)

	// The radio has heard them, so the lookups find them (R124).
	for _, id := range []int32{1002, 1005} {
		e.heardAt(t, e.sys, id, time.Now().Add(-time.Hour))
	}
	want := map[int32]string{1001: "Dispatch North", 1002: "FGD 41", 1005: "Strike Team 540", 1006: "Fireground 77"}
	c, _ := e.catalogue(t)
	for _, x := range c.Talkgroups {
		if x.Name != want[x.ID] {
			t.Errorf("catalogue: %d is %q, want %q", x.ID, x.Name, want[x.ID])
		}
	}
	a := e.pub(t, "GET", public.FiregroundURL("41"), "")
	if got := decodeJSON[public.FiregroundResponse](t, a.body); a.status != 200 || got.Talkgroup.Name != "FGD 41" {
		t.Errorf("fireground 41: %s", a)
	}
	a = e.pub(t, "GET", public.FiregroundsPath+"?n=540&n=41", "")
	if got := decodeJSON[public.FiregroundsResponse](t, a.body); a.status != 200 || len(got.Talkgroups) != 2 ||
		got.Talkgroups[0].Name != "Strike Team 540" || got.Talkgroups[1].Name != "FGD 41" {
		t.Errorf("firegrounds 540, 41: %s", a)
	}

	// Search: "Fireground" and the number still find them, and so does
	// the shown name.
	for q, ids := range map[string][]int32{
		"Fireground":     {1002, 1005, 1006},
		"fireground 41":  {1002},
		"FGD 41":         {1002},
		"fgd":            {1002},
		"41":             {1002},
		"540":            {1005},
		"Strike Team":    {1005},
		"Dispatch North": {1001},
	} {
		if got := e.search(t, q); !slices.Equal(got, ids) {
			t.Errorf("search %q = %v, want %v", q, got, ids)
		}
	}

	// The call details, recent calls and the live feed.
	l := e.listen(t, []any{1002}, nil)
	now := time.Now().UnixMilli()
	x, xid := rec.start(1002, nil, 5001, now)
	start := l.wait("1002's start", isEvent(gate.TypeCallStart, xid))
	if start.Talkgroup.Name != "FGD 41" || start.Talkgroup.Label != "FG 41" {
		t.Errorf("call_start = %s", start.Raw)
	}
	rec.frames(x, 0, 3, 'x')
	rec.end(x, now+3000)
	if end := l.wait("1002's end", isEvent(gate.TypeCallEnd, xid)); end.Talkgroup.Name != "FGD 41" {
		t.Errorf("call_end = %s", end.Raw)
	}
	id := e.uploadAt(t, rec.key, 9001, 1005, nil, fixtureTime, 5001)
	if cs := e.publicCalls(t, id); len(cs) != 1 || cs[0].Talkgroup.Name != "Strike Team 540" {
		t.Errorf("call details: %+v", cs)
	}
	if got := e.recent(t, around(fixtureTime)); len(got.Calls) != 1 || got.Calls[0].Talkgroup.Name != "Strike Team 540" {
		t.Errorf("recent calls: %+v", got.Calls)
	}

	// The admin API keeps the stored name, with the shown one beside it
	// only where they differ; renaming it with the number takes the rule
	// off.
	_, rows := e.table(t)
	for id, shown := range map[int64]string{1001: "", 1002: "FGD 41", 1005: "Strike Team 540", 1006: ""} {
		r := rows[[2]int64{e.sys, id}]
		if r.ShownName != shown {
			t.Errorf("admin table: %d (%q) shown as %q, want %q", id, r.Name, r.ShownName, shown)
		}
	}
	if r := rows[[2]int64{e.sys, 1002}]; r.Name != "Fireground" {
		t.Errorf("admin table: 1002's stored name is %q", r.Name)
	}
	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"name": "Fireground 41 North"}, 200)
	if _, rows = e.table(t); rows[[2]int64{e.sys, 1002}].ShownName != "" {
		t.Errorf("1002 renamed with its number: shown as %q", rows[[2]int64{e.sys, 1002}].ShownName)
	}
	if got, _ := e.catalogueTalkgroup(t, 1002); got.Name != "Fireground 41 North" {
		t.Errorf("1002 renamed with its number: catalogue names it %q", got.Name)
	}
}
