package server_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/public"
	"github.com/RIKIKU/RadioArchive/internal/server"
)

// The live fireground list (SPEC.md R124, A58): the fireground channel
// numbers of public talkgroups that aren't quiet, by the listener's lists'
// own quiet rule, for PagerArchive's Listen links.

// available asks for the live fireground list, signed out and with no
// token, and checks what every answer has.
func (e *env) available(t *testing.T) (answer, []int32) {
	t.Helper()
	a := e.pub(t, "GET", public.FiregroundAvailablePath, "")
	if a.status != 200 || a.header.Get("Cache-Control") != public.FiregroundAvailableCache ||
		a.header.Get("Content-Type") != "application/json" {
		t.Fatalf("the live fireground list: %s", a)
	}
	got := decodeJSON[public.FiregroundAvailable](t, a.body)
	at, err := time.Parse(time.RFC3339, got.AsOf)
	// as_of is when quiet was read, which is at most 30 s old.
	if now := e.clock.now(); err != nil || !strings.HasSuffix(got.AsOf, "Z") || at.After(now) || now.Sub(at) > 31*time.Second {
		t.Errorf("as_of %q, want the gate's clock, %s, in UTC, or up to 30 s before it", got.AsOf, now.UTC().Format(time.RFC3339))
	}
	if got.Channels == nil || !slices.IsSorted(got.Channels) {
		t.Errorf("channels %v: want a list, ascending", got.Channels)
	}
	return a, got.Channels
}

// TestIntegrationFiregroundAvailable: a fireground number is listed while
// its public talkgroup isn't quiet; quiet is the listener's lists' rule
// (the window, receiving time only, the exemptions, the first call), and a
// hidden, ignored or unknown number answers exactly as no number does.
func TestIntegrationFiregroundAvailable(t *testing.T) {
	e := newEnv(t)
	_, key := e.recorder(t)
	sys := e.sys
	now := time.Now().UTC().Truncate(time.Second)
	e.clock.set(now)
	day := 24 * time.Hour
	ago := func(d float64) time.Time { return now.Add(-time.Duration(d * float64(day))) }
	tg := func(id int) string { return fmt.Sprintf("/systems/%d/talkgroups/%d", sys, id) }
	check := func(what string, want ...int32) answer {
		t.Helper()
		a, got := e.available(t)
		if want == nil {
			want = []int32{}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: channels %v, want %v", what, got, want)
		}
		// The listener's lists agree: a number is listed exactly when the
		// catalogue doesn't mark its talkgroup quiet.
		c, _ := e.catalogue(t)
		var shown []int32
		for _, x := range c.Talkgroups {
			if x.FiregroundChannel != nil && !x.Quiet {
				shown = append(shown, *x.FiregroundChannel)
			}
		}
		slices.Sort(shown)
		if !slices.Equal(shown, got) {
			t.Errorf("%s: the catalogue shows %v not quiet, the list says %v", what, shown, got)
		}
		return a
	}

	// The fixture's 1002 is fireground 41; public 1001 becomes 508. With
	// nothing received yet, nothing is quiet (R116): both are listed.
	e.mustAdmin(t, "PATCH", tg(1001), map[string]any{"fireground_channel": 508}, 200)
	none := check("a new deployment", 41, 508)

	// Hidden 1003 with 999 and ignored 1004 with 998 aren't listed, and the
	// answer is byte for byte the one without them (R32, R33).
	e.mustAdmin(t, "PATCH", tg(1003), map[string]any{"fireground_channel": 999}, 200)
	if a := check("hidden 1003 is 999", 41, 508); a.String() != none.String() {
		t.Errorf("with hidden 999 it answers\n%s\nbut without it\n%s", a, none)
	}
	e.mustAdmin(t, "PATCH", tg(1004), map[string]any{"fireground_channel": 998}, 200)
	if a := check("ignored 1004 is 998", 41, 508); a.String() != none.String() {
		t.Errorf("with ignored 998 it answers\n%s\nbut without it\n%s", a, none)
	}
	// Hidden and public on one number can't be: a number is unique across
	// the deployment (R100), so public 1001 can't take hidden 1003's 999,
	// and 999 stays unlisted.
	e.wantRefusal(t, "PATCH", tg(1001), map[string]any{"fireground_channel": 999}, 409, "fireground_channel_taken")
	check("1001 refused 999", 41, 508)
	// The number follows its talkgroup's state: hiding 1001 takes 508 out
	// at the next request, and making it public again brings it back.
	e.mustAdmin(t, "PATCH", tg(1001), map[string]any{"state": "hidden"}, 200)
	check("1001 hidden", 41)
	e.mustAdmin(t, "PATCH", tg(1001), map[string]any{"state": "public"}, 200)
	check("1001 public again", 41, 508)

	// A whole window received: 1001, heard a day ago, is listed; 1002,
	// never heard, is quiet and left out.
	e.receiving(t, sys, [2]time.Time{ago(30), now})
	e.heardAt(t, sys, 1001, ago(1))
	check("508 heard a day ago", 508)

	// After the quiet window it's left out.
	e.heardAt(t, sys, 1001, ago(8))
	check("508 heard 8 days ago")

	// The time the recorders were down doesn't count (R115): heard 12.5
	// days ago, with an outage of 8 days, only 4.5 days of receiving count.
	e.heardAt(t, sys, 1001, ago(12.5))
	e.receiving(t, sys, [2]time.Time{ago(2), now}, [2]time.Time{ago(30), ago(10)})
	check("an outage of 8 days", 508)
	// An outage of 4: 8.5 days count, and it's quiet.
	e.receiving(t, sys, [2]time.Time{ago(2), now}, [2]time.Time{ago(30), ago(6)})
	check("an outage of 4 days")

	// Always show is never quiet, on the talkgroup or its tag.
	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"always_show": true}, 200)
	check("1002 shown always", 41)
	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"always_show": false}, 200)
	check("1002 not shown always")
	var fireground int64
	for _, x := range decodeJSON[[]server.Label](t, e.mustAdmin(t, "GET", "/tags", nil, 200)) {
		if x.Name == "fireground" {
			fireground = x.ID
		}
	}
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/tags/%d", fireground), map[string]any{"always_show": true}, 200)
	check("the fireground tag shown always", 41)
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/tags/%d", fireground), map[string]any{"always_show": false}, 200)
	check("the fireground tag not shown always")

	// A call patched with hidden 1003 brings nothing back (R115, P1); 1001's
	// next call of its own brings 508 back at once, with no wait for the
	// next read of quiet.
	e.uploadAt(t, key, 1, 1001, []int32{1003}, now.Add(-time.Minute), 5001)
	check("a call on 1001 patched with hidden 1003")
	e.uploadAt(t, key, 2, 1001, nil, now.Add(-time.Minute), 5001)
	check("a call on 1001", 508)

	// A later read of quiet says so in as_of.
	e.clock.set(now.Add(time.Minute))
	check("a minute later", 508)
}
