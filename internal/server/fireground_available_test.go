package server_test

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/public"
	"github.com/RIKIKU/RadioArchive/internal/server"
)

// The live fireground list (SPEC.md R124, A58): the fireground channel
// numbers of public talkgroups the radio has heard within 30 days of
// receiving time (owner, 2026-12-14), for PagerArchive's Listen links. The
// fireground lookups answer links by the same rule.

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

// TestIntegrationFiregroundAvailable: a fireground number is listed once
// the radio has heard its public talkgroup, within 30 days of receiving
// time (an outage stops the clock), on a call listeners may have; Always
// show and the quiet window change nothing; a hidden, ignored or unknown
// number answers exactly as no number does; and the fireground lookups
// find exactly the numbers listed.
func TestIntegrationFiregroundAvailable(t *testing.T) {
	e := newEnv(t)
	_, key := e.recorder(t)
	sys := e.sys
	now := time.Now().UTC().Truncate(time.Second)
	e.clock.set(now)
	day := 24 * time.Hour
	ago := func(d float64) time.Time { return now.Add(-time.Duration(d * float64(day))) }
	tg := func(id int) string { return fmt.Sprintf("/systems/%d/talkgroups/%d", sys, id) }
	unknown := e.pub(t, "GET", public.FiregroundURL("99"), "")
	if unknown.status != 404 {
		t.Fatalf("fireground 99: %s", unknown)
	}
	none := e.pub(t, "GET", public.FiregroundsPath+"?"+public.FiregroundsParam+"=99", "")
	check := func(what string, want ...int32) answer {
		t.Helper()
		a, got := e.available(t)
		if want == nil {
			want = []int32{}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: channels %v, want %v", what, got, want)
		}
		// The links agree: each lookup finds exactly the numbers listed, and
		// one not listed answers as an unknown number does.
		var asked []string
		for _, n := range []int32{41, 508, 998, 999} {
			s := strconv.Itoa(int(n))
			asked = append(asked, s)
			one := e.pub(t, "GET", public.FiregroundURL(s), "")
			if listed := slices.Contains(got, n); listed && one.status != 200 || !listed && one.String() != unknown.String() {
				t.Errorf("%s: fireground %d (listed %v) answers %s", what, n, listed, one)
			}
		}
		several := e.pub(t, "GET", public.FiregroundsPath+"?"+url.Values{public.FiregroundsParam: asked}.Encode(), "")
		found := []int32{}
		for _, x := range decodeJSON[public.FiregroundsResponse](t, several.body).Talkgroups {
			found = append(found, *x.FiregroundChannel)
		}
		slices.Sort(found)
		if several.status != 200 || !slices.Equal(found, got) {
			t.Errorf("%s: the several-number lookup finds %v, the list says %v", what, found, got)
		}
		if len(got) == 0 && several.String() != none.String() {
			t.Errorf("%s: nothing listed, but the several-number lookup answers\n%s\nnot\n%s", what, several, none)
		}
		return a
	}

	// The fixture's 1002 is fireground 41; public 1001 becomes 508. Neither
	// has been heard, so neither is listed, even in the new deployment's
	// grace, when nothing is quiet (R116).
	e.mustAdmin(t, "PATCH", tg(1001), map[string]any{"fireground_channel": 508}, 200)
	check("a new deployment, nothing heard")
	e.heardAt(t, sys, 1001, ago(1))
	without := check("1001 heard a day ago", 508)

	// Hidden 1003 with 999 and ignored 1004 with 998 aren't listed, heard
	// or not, and the answer is byte for byte the one without them (R32,
	// R33).
	e.mustAdmin(t, "PATCH", tg(1003), map[string]any{"fireground_channel": 999}, 200)
	e.heardAt(t, sys, 1003, ago(1))
	if a := check("hidden 1003 is 999", 508); a.String() != without.String() {
		t.Errorf("with hidden 999 it answers\n%s\nbut without it\n%s", a, without)
	}
	e.mustAdmin(t, "PATCH", tg(1004), map[string]any{"fireground_channel": 998}, 200)
	e.heardAt(t, sys, 1004, ago(1))
	if a := check("ignored 1004 is 998", 508); a.String() != without.String() {
		t.Errorf("with ignored 998 it answers\n%s\nbut without it\n%s", a, without)
	}
	// Hidden and public on one number can't be: a number is unique across
	// the deployment (R100), so public 1001 can't take hidden 1003's 999,
	// and 999 stays unlisted.
	e.wantRefusal(t, "PATCH", tg(1001), map[string]any{"fireground_channel": 999}, 409, "fireground_channel_taken")
	check("1001 refused 999", 508)
	// The number follows its talkgroup's state: hiding 1001 takes 508 out
	// at the next request, and making it public again brings it back.
	e.mustAdmin(t, "PATCH", tg(1001), map[string]any{"state": "hidden"}, 200)
	check("1001 hidden")
	e.mustAdmin(t, "PATCH", tg(1001), map[string]any{"state": "public"}, 200)
	check("1001 public again", 508)

	// 40 days received: heard within the last 30, it's listed, quiet or
	// not; heard before them, it isn't.
	e.receiving(t, sys, [2]time.Time{ago(40), now})
	check("heard a day ago, 40 days received", 508)
	e.heardAt(t, sys, 1001, ago(29))
	check("heard 29 days ago, and quiet", 508)
	if c, _ := e.catalogue(t); !quietIn(c, 1001) {
		t.Error("1001 heard 29 days ago isn't quiet")
	}
	e.heardAt(t, sys, 1001, ago(31))
	check("heard 31 days ago")

	// The time the recorders were down doesn't count (R115): heard 35 days
	// ago with an outage of 8, only 27 days of receiving count.
	e.heardAt(t, sys, 1001, ago(35))
	e.receiving(t, sys, [2]time.Time{ago(2), now}, [2]time.Time{ago(40), ago(10)})
	check("an outage of 8 days", 508)
	// An outage of 4: 31 days count, and it isn't.
	e.receiving(t, sys, [2]time.Time{ago(2), now}, [2]time.Time{ago(40), ago(6)})
	check("an outage of 4 days")

	// Always show, on the talkgroup or its tag, keeps 1002 in the lists but
	// doesn't make the radio hear it: 41 stays out.
	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"always_show": true}, 200)
	check("1002 shown always")
	if c, _ := e.catalogue(t); quietIn(c, 1002) {
		t.Error("1002, shown always, is quiet")
	}
	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"always_show": false}, 200)
	var fireground int64
	for _, x := range decodeJSON[[]server.Label](t, e.mustAdmin(t, "GET", "/tags", nil, 200)) {
		if x.Name == "fireground" {
			fireground = x.ID
		}
	}
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/tags/%d", fireground), map[string]any{"always_show": true}, 200)
	check("the fireground tag shown always")
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/tags/%d", fireground), map[string]any{"always_show": false}, 200)

	// A call patched with hidden 1003 brings nothing back (R115, P1); 1001's
	// next call of its own brings 508 back at once, with no wait for the
	// next read, and 1002's first call brings 41.
	e.uploadAt(t, key, 1, 1001, []int32{1003}, now.Add(-time.Minute), 5001)
	check("a call on 1001 patched with hidden 1003")
	e.uploadAt(t, key, 2, 1001, nil, now.Add(-time.Minute), 5001)
	check("a call on 1001", 508)
	e.uploadAt(t, key, 3, 1002, nil, now.Add(-time.Minute), 5001)
	check("a call on 1002", 41, 508)

	// A delayed channel can't be listened to live (R23): never listed.
	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"delay_minutes": 5}, 200)
	check("1002 delayed", 508)
	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"delay_minutes": 0}, 200)
	check("1002 not delayed", 41, 508)

	// A later read says so in as_of.
	e.clock.set(now.Add(time.Minute))
	check("a minute later", 41, 508)
}

// quietIn says whether the catalogue marks a talkgroup quiet.
func quietIn(c public.Catalogue, id int32) bool {
	for _, x := range c.Talkgroups {
		if x.ID == id {
			return x.Quiet
		}
	}
	return false
}
