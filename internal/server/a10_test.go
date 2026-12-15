package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
	"github.com/RIKIKU/RadioArchive/internal/gate"
	"github.com/RIKIKU/RadioArchive/internal/public"
	"github.com/RIKIKU/RadioArchive/internal/server"
	"github.com/RIKIKU/RadioArchive/web"
)

// The A10 harness (SPEC.md A10, R32, ADR 0004): every public route,
// exercised with a hidden talkgroup's calls.
//
// a10Probes holds, for each public route and app route the server mounts,
// requests that name one call. TestIntegrationA10 fails while any public route has no
// probes, so a new surface (the catalogue, search, the live feed, zips) joins
// the harness to exist. Surfaces that name no call (the catalogue, search)
// add probes that ignore the ID; the leak check still applies to them.
var a10Probes = map[string][]a10Probe{
	"QUERY " + public.CallsPath:     callListProbes("QUERY"),
	"POST " + public.CallsPath:      callListProbes("POST"),
	"GET " + public.RecentCallsPath: recentProbes("GET"),
	// The same search with its parameters in a JSON body (ADR 0016), for a
	// set of talkgroups too long for a URL: the same probes, as bodies.
	"QUERY " + public.RecentCallsPath: recentProbes("QUERY"),
	"POST " + public.RecentCallsPath:  recentProbes("POST"),
	"GET " + public.RecordingPath: {
		{"whole", func(f *a10World, id string) *http.Request { return f.req("GET", public.RecordingURL(id), "") }},
		{"a range", func(f *a10World, id string) *http.Request {
			r := f.req("GET", public.RecordingURL(id), "")
			r.Header.Set("Range", "bytes=0-99")
			return r
		}},
		{"HEAD", func(f *a10World, id string) *http.Request { return f.req("HEAD", public.RecordingURL(id), "") }},
	},
	// The single-call download (R62, R63): its file name names the
	// talkgroup, so a leak would be in Content-Disposition.
	"GET " + public.DownloadPath: {
		{"whole", func(f *a10World, id string) *http.Request { return f.req("GET", public.DownloadURL(id), "") }},
		{"a range", func(f *a10World, id string) *http.Request {
			r := f.req("GET", public.DownloadURL(id), "")
			r.Header.Set("Range", "bytes=100-")
			return r
		}},
		{"HEAD", func(f *a10World, id string) *http.Request { return f.req("HEAD", public.DownloadURL(id), "") }},
	},
	// Zips (R65, ADR 0015): the list packed in a GET URL, or in a QUERY or
	// POST body. A call left out leaves no trace: the zip of a list naming
	// it is the zip of the list without it.
	"GET " + public.ZipPath:       zipProbes("GET"),
	"QUERY " + public.ZipListPath: zipProbes("QUERY"),
	"POST " + public.ZipListPath:  zipProbes("POST"),
	// A call's link (R61, R74; ADR 0017): the app's page with the call's
	// preview, a page route's, from the public API through the gate. An
	// unavailable call's is the app's own page, 404, whatever the reason.
	"GET " + public.CallLinkPath: {
		{"the call's link", func(f *a10World, id string) *http.Request { return f.req("GET", public.CallLinkURL(id), "") }},
		{"in a saved look", func(f *a10World, id string) *http.Request {
			r := f.req("GET", public.CallLinkURL(id), "")
			r.Header.Set("Cookie", "look=console; theme=dark")
			return r
		}},
		{"with a query", func(f *a10World, id string) *http.Request {
			return f.req("GET", public.CallLinkURL(id)+"?t="+url.QueryEscape(id), "")
		}},
		{"in capitals", func(f *a10World, id string) *http.Request {
			return f.req("GET", public.CallLinkURL(strings.ToUpper(id)), "")
		}},
		{"HEAD", func(f *a10World, id string) *http.Request { return f.req("HEAD", public.CallLinkURL(id), "") }},
	},
	// The app shell (web): its one page, sent for any other path outside
	// the API, one naming a call among them, and in the listener's saved
	// look; its files; and robots.txt. None of it may depend on the call a
	// path names.
	"GET /": {
		{"the Listen page", func(f *a10World, id string) *http.Request { return f.req("GET", "/", "") }},
		{"a path below a call's link", func(f *a10World, id string) *http.Request { return f.req("GET", "/calls/"+id+"/more", "") }},
		{"a path naming a call, in a saved look", func(f *a10World, id string) *http.Request {
			r := f.req("GET", "/recent?call="+id+"&t="+id, "")
			r.Header.Set("Cookie", "look=console; theme=dark")
			return r
		}},
		// A shared conversation's page (R66; ADR 0020): its list is in the
		// fragment, which no browser sends, so the server sees only
		// /conversation. Sent in the path or query by hand, it still
		// mustn't change the page.
		{"a shared conversation's list in a query", func(f *a10World, id string) *http.Request {
			return f.req("GET", "/conversation?c="+conversationPacked(f, id), "")
		}},
		{"a shared conversation's list in the path", func(f *a10World, id string) *http.Request {
			r := f.req("GET", "/conversation/"+conversationPacked(f, id), "")
			r.Header.Set("Cookie", "look=console; theme=dark")
			return r
		}},
		{"a file of the app", func(f *a10World, id string) *http.Request { return f.req("GET", "/_app/immutable/start.js", "") }},
	},
	"GET /robots.txt": {
		{"robots.txt", func(f *a10World, id string) *http.Request { return f.req("GET", "/robots.txt", "") }},
	},
	// Android App Links (ADR 0058): the deployment's setting, never data.
	"GET " + web.AssetLinksPath: {
		{"assetlinks.json", func(f *a10World, id string) *http.Request { return f.req("GET", web.AssetLinksPath, "") }},
		{"HEAD", func(f *a10World, id string) *http.Request { return f.req("HEAD", web.AssetLinksPath, "") }},
	},
	// A call's picture (ADR 0061), by the key the catalogue gives its
	// talkgroup: 1001's is served; hidden 1003's own picture and ignored
	// 1005's answer as a key no picture has.
	"GET " + public.ArtworkPath: {
		{"the picture", func(f *a10World, id string) *http.Request { return f.req("GET", f.pictureOf(id), "") }},
		{"HEAD", func(f *a10World, id string) *http.Request { return f.req("HEAD", f.pictureOf(id), "") }},
	},
	// The catalogue and search name no call: their probes ignore the ID,
	// so every answer must be the same, and none may name 1003 or 1005.
	"GET " + public.CataloguePath: {
		{"whole", func(f *a10World, _ string) *http.Request { return f.req("GET", public.CataloguePath, "") }},
		{"HEAD", func(f *a10World, _ string) *http.Request { return f.req("HEAD", public.CataloguePath, "") }},
	},
	// The speaker stream (R138; ADR 0081), by the headers it would start
	// with: a set naming the talkgroup, whatever it is, answers the same.
	// What it plays is TestIntegrationA10Stream's.
	"GET " + public.StreamPath: {
		{"names 1003", func(f *a10World, _ string) *http.Request { return f.req("HEAD", public.StreamPath+"?set=1003", "") }},
		{"names everything", func(f *a10World, _ string) *http.Request {
			return f.req("HEAD", public.StreamPath+"?set=1000-1010", "")
		}},
	},
	"GET " + public.SearchPath: {
		{"empty query", searchProbe("")},
		{"no query", func(f *a10World, _ string) *http.Request { return f.req("GET", public.SearchPath, "") }},
		{"1003's ID", searchProbe("1003")},
		{"1003's name", searchProbe("Admin")},
		{"1003's label", searchProbe("ADMIN")},
		{"1003's tag", searchProbe("admin")},
		{"1003's group", searchProbe("Covert group")},
		{"1005's name", searchProbe("Covert ops")},
		{"part of an ID", searchProbe("100")},
	},
	// Unit search (R32; ADR 0019) for the unit heard on one call alone: by
	// its ID, its alias and the start of it, in other case. A unit heard
	// only on an unavailable call must answer as one never heard (the
	// deleted call's). Searches every alias and ID shares ignore the call:
	// they find the public calls' units, and nothing of the rest.
	"GET " + public.UnitSearchPath: {
		{"its unit's ID", func(f *a10World, id string) *http.Request { return f.unitReq("GET", fmt.Sprint(f.unit[id])) }},
		{"its unit's alias", func(f *a10World, id string) *http.Request { return f.unitReq("GET", f.alias[id]) }},
		{"the start of its unit's alias", func(f *a10World, id string) *http.Request {
			return f.unitReq("GET", strings.ToLower(f.alias[id][:len(f.alias[id])-1]))
		}},
		{"a word every alias has", func(f *a10World, _ string) *http.Request { return f.unitReq("GET", "callsign") }},
		{"a digit every ID starts with", func(f *a10World, _ string) *http.Request { return f.unitReq("GET", "7") }},
		// A range alias (ADR 0019) whose radios are heard only on the call,
		// by its alias, its radio IDs and the start of them, and the radio
		// only it names, by its ID. A range heard only on an unavailable
		// call must answer as one never heard.
		{"its unit's range's alias", func(f *a10World, id string) *http.Request { return f.unitReq("GET", f.fleet[id]) }},
		{"its unit's range's radio IDs", func(f *a10World, id string) *http.Request {
			return f.unitReq("GET", unitSpan(f.unit[id]))
		}},
		{"the start of its unit's range's radio IDs", func(f *a10World, id string) *http.Request {
			return f.unitReq("GET", fmt.Sprintf("%d-", f.unit[id]))
		}},
		{"a radio only its unit's range names", func(f *a10World, id string) *http.Request {
			return f.unitReq("GET", fmt.Sprint(f.unit[id]+1))
		}},
		{"a word every range has", func(f *a10World, _ string) *http.Request { return f.unitReq("GET", "fleet") }},
		{"HEAD", func(f *a10World, id string) *http.Request { return f.unitReq("HEAD", f.alias[id]) }},
	},
	// A radio's page (R131; ADR 0077): the unit heard on the call alone,
	// with an alias of its own, and the radio only its range names. A
	// radio heard only on an unavailable call answers as one never heard
	// (the deleted call's).
	"GET " + public.UnitPath: {
		{"its unit", func(f *a10World, id string) *http.Request {
			return f.req("GET", public.UnitURL(f.e.sys, f.unit[id]), "")
		}},
		{"a radio only its unit's range names", func(f *a10World, id string) *http.Request {
			return f.req("GET", public.UnitURL(f.e.sys, f.unit[id]+1), "")
		}},
		{"HEAD", func(f *a10World, id string) *http.Request {
			return f.req("HEAD", public.UnitURL(f.e.sys, f.unit[id]), "")
		}},
	},
	// The fireground lookup names a talkgroup by its number: a public
	// call's probe asks for 1002's (41, with and without a leading zero),
	// a deleted call's for one no talkgroup has (99), and every other for
	// 1003's (hidden) or 1005's (ignored), which must answer as 99 does.
	"GET " + public.FiregroundPath: {
		{"by number", func(f *a10World, id string) *http.Request {
			return f.req("GET", public.FiregroundURL(f.fireground(id)), "")
		}},
		{"HEAD", func(f *a10World, id string) *http.Request {
			return f.req("HEAD", public.FiregroundURL(f.fireground(id)), "")
		}},
	},
	// Several numbers at once (ADR 0057): the same number alone, and twice
	// beside one no talkgroup has. A hidden or ignored number's answer must
	// equal the deleted call's, which names no talkgroup.
	"GET " + public.FiregroundsPath: {
		{"one number", func(f *a10World, id string) *http.Request { return f.firegrounds(f.fireground(id)) }},
		{"twice, beside an unknown one", func(f *a10World, id string) *http.Request {
			n := f.fireground(id)
			return f.firegrounds("98", n, "0"+n)
		}},
		{"HEAD", func(f *a10World, id string) *http.Request {
			r := f.firegrounds(f.fireground(id))
			r.Method = "HEAD"
			return r
		}},
	},
	// The live fireground list (R124) names no call: every probe gets the
	// same list, which TestIntegrationA10 checks holds 41 alone, never
	// hidden 1003's 43 or ignored 1005's 45.
	"GET " + public.FiregroundAvailablePath: {
		{"the list", func(f *a10World, _ string) *http.Request { return f.req("GET", public.FiregroundAvailablePath, "") }},
		{"HEAD", func(f *a10World, _ string) *http.Request { return f.req("HEAD", public.FiregroundAvailablePath, "") }},
	},
}

// firegrounds asks the several-number fireground lookup for ns.
func (f *a10World) firegrounds(ns ...string) *http.Request {
	return f.req("GET", public.FiregroundsPath+"?"+url.Values{public.FiregroundsParam: ns}.Encode(), "")
}

// recentProbes search recent calls (R46) around one call: a range holding
// only it, filters naming its talkgroup (for a hidden call, 1003 or 1005;
// for a deleted one, 4711, which doesn't exist), alone, beside public 1001
// and by system, a unit and a range of units heard only on it, and cursors made from it, both
// ways. Every unavailable call's answer must equal a deleted call's. GET
// sends them in the query string; QUERY and POST in a JSON body (ADR 0016).
func recentProbes(method string) []a10Probe {
	window := func(f *a10World) url.Values {
		return url.Values{"from": {"2025-11-24T15:00:00Z"}, "to": {"2025-11-24T17:00:00Z"}}
	}
	probe := func(name string, q func(f *a10World, id string) url.Values) a10Probe {
		return a10Probe{name, func(f *a10World, id string) *http.Request {
			if method != "GET" {
				return f.req(method, public.RecentCallsPath, searchBody(q(f, id)))
			}
			return f.req("GET", public.RecentCallsPath+"?"+q(f, id).Encode(), "")
		}}
	}
	with := func(v url.Values, kv ...string) url.Values {
		for i := 0; i+1 < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	cursor := func(f *a10World, id string) string {
		if _, ok := gate.ParseCallID(id); !ok {
			id = f.unavailable["never stored"]
		}
		return public.Cursor(f.at[id], id)
	}
	probes := []a10Probe{
		probe("a range holding only it", func(f *a10World, id string) url.Values {
			return url.Values{"from": {f.at[id].Format(time.RFC3339)}, "to": {f.at[id].Add(time.Second).Format(time.RFC3339)}}
		}),
		probe("a range holding only it, oldest first", func(f *a10World, id string) url.Values {
			return url.Values{"from": {f.at[id].Format(time.RFC3339)}, "to": {f.at[id].Add(time.Second).Format(time.RFC3339)},
				"order": {"oldest"}}
		}),
		probe("every talkgroup", func(f *a10World, _ string) url.Values { return window(f) }),
		probe("naming its talkgroup", func(f *a10World, id string) url.Values {
			return with(window(f), "talkgroups", f.names[id])
		}),
		probe("naming its talkgroup and 1001", func(f *a10World, id string) url.Values {
			return with(window(f), "talkgroups", "1001,"+f.names[id])
		}),
		probe("naming its talkgroup by system", func(f *a10World, id string) url.Values {
			return with(window(f), "talkgroups", fmt.Sprintf("%d.%s", f.e.sys, f.names[id]))
		}),
		probe("a unit heard only on it", func(f *a10World, id string) url.Values {
			return with(window(f), "unit", fmt.Sprint(f.unit[id]))
		}),
		probe("a unit heard only on it, by system", func(f *a10World, id string) url.Values {
			return with(window(f), "unit", fmt.Sprintf("%d.%d", f.e.sys, f.unit[id]))
		}),
		// A range whose radios are heard only on it (ADR 0019): for an
		// unavailable call, an empty range's answer.
		probe("a range of units heard only on it", func(f *a10World, id string) url.Values {
			return with(window(f), "unit", unitSpan(f.unit[id]))
		}),
		probe("a range of units heard only on it, by system", func(f *a10World, id string) url.Values {
			return with(window(f), "unit", fmt.Sprintf("%d.%s", f.e.sys, unitSpan(f.unit[id])))
		}),
		probe("a cursor made from it", func(f *a10World, id string) url.Values {
			return with(window(f), "cursor", cursor(f, id))
		}),
		probe("a cursor made from it, oldest first", func(f *a10World, id string) url.Values {
			return with(window(f), "cursor", cursor(f, id), "order", "oldest")
		}),
		probe("a page of one", func(f *a10World, _ string) url.Values { return with(window(f), "limit", "1") }),
	}
	if method != "GET" {
		return probes
	}
	return append(probes, a10Probe{"HEAD", func(f *a10World, id string) *http.Request {
		return f.req("HEAD", public.RecentCallsPath+"?"+with(window(f), "talkgroups", f.names[id]).Encode(), "")
	}})
}

// searchBody is a search's query string as the JSON body QUERY and POST
// take (ADR 0016): talkgroups as a list, limit as a number.
func searchBody(q url.Values) string {
	body := map[string]any{}
	for name := range q {
		v := q.Get(name)
		switch name {
		case "talkgroups":
			body[name] = strings.Split(v, ",")
		case "limit":
			body[name] = json.Number(v)
		default:
			body[name] = v
		}
	}
	b, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func searchProbe(q string) func(f *a10World, _ string) *http.Request {
	return func(f *a10World, _ string) *http.Request {
		return f.req("GET", public.SearchPath+"?q="+url.QueryEscape(q), "")
	}
}

func (f *a10World) unitReq(method, q string) *http.Request {
	return f.req(method, public.UnitSearchPath+"?q="+url.QueryEscape(q), "")
}

// fireground is the fireground channel number a probe for call id asks for.
func (f *a10World) fireground(id string) string {
	switch {
	case id == f.public[0]:
		return "041"
	case id == f.public[1]:
		return "41"
	case id == f.deleted:
		return "99"
	case strings.Contains(f.callName[id], "1005"):
		return "45"
	case strings.HasPrefix(f.callName[id], "never"):
		return "0043"
	}
	return "43"
}

// appBuild stands in for the browser app's build (web/build) in the
// server's tests, which don't build the frontend. The browser tests
// (web/tests) and e2e-a10.sh run the real one, in the binary. Its script
// holds the admin menu's words, as the real build's does: the menu's
// "Admin" (R84) is the frame's, which every visitor's browser gets, and
// not 1003's name (ADR 0027).
var appBuild = fstest.MapFS{
	"index.html": {Data: []byte(`<!doctype html>
<html lang="en-AU"><head><title>RadioArchive</title><script type="module" src="/_app/immutable/start.js"></script></head>
<body><div style="display: contents"></div></body></html>`)},
	"_app/immutable/start.js": {Data: []byte(`export const admin = { id: "admin", label: "Admin", entries: ["Recorders", "Settings"] };` + "\n")},
}

// testAppLinks are the test server's Android App Links (ADR 0058).
var testAppLinks = []web.AppLink{{Package: "io.example.radio",
	Fingerprints: []string{"15:75:26:74:5E:C7:11:23:68:1E:1D:2C:2A:2D:BF:49:C3:1E:83:4B:C7:8B:0B:BF:95:7D:56:0A:60:FA:A8:CB"}}}

// appChrome is the app's own files under _app, as built: the UI chrome
// every page ships, the same whoever asks and whatever a path names. A10's
// literal check doesn't apply inside them (ADR 0027): each is blanked as
// a whole file, byte for byte, so anything an answer holds besides one of
// them, a page built from the shell included, is still checked.
func appChrome() []string {
	var out []string
	for name, f := range appBuild {
		if strings.HasPrefix(name, "_app/") {
			out = append(out, string(f.Data))
		}
	}
	return out
}

func callListProbes(method string) []a10Probe {
	return []a10Probe{
		{"alone", func(f *a10World, id string) *http.Request {
			return f.req(method, public.CallsPath, fmt.Sprintf(`{"ids":[%q]}`, id))
		}},
		{"between public calls", func(f *a10World, id string) *http.Request {
			return f.req(method, public.CallsPath, fmt.Sprintf(`{"ids":[%q,%q,%q]}`, f.public[0], id, f.public[1]))
		}},
		// The basket's availability check (R64, R67; ADR 0018): the
		// basket's calls in its order, a call never stored among them.
		// Each public call's details carry when retention will delete it,
		// which must be the same whatever else the basket holds.
		{"a basket's check", func(f *a10World, id string) *http.Request {
			return f.req(method, public.CallsPath, fmt.Sprintf(`{"ids":[%q,%q,%q,%q]}`,
				f.public[1], id, f.unavailable["never stored"], f.public[0]))
		}},
	}
}

// conversationPacked is a shared conversation's list (ADR 0020), as its
// link's fragment holds it: ADR 0015's packing of one conversation naming
// a public call and then id.
func conversationPacked(f *a10World, id string) string {
	return strings.TrimPrefix(public.ZipURL(public.ZipRequest{Conversations: []public.ZipConversation{
		{Name: "Structure fire", Note: "A note", Calls: []string{f.public[0], id}},
	}}), "/api/v1/zip/")
}

func zipProbes(method string) []a10Probe {
	probes := []a10Probe{
		{"alone", func(f *a10World, id string) *http.Request {
			return f.zipReq(method, public.ZipRequest{Calls: []string{id}})
		}},
		{"between public calls", func(f *a10World, id string) *http.Request {
			return f.zipReq(method, public.ZipRequest{Calls: []string{f.public[0], id, f.public[1]}})
		}},
		{"in a conversation", func(f *a10World, id string) *http.Request {
			return f.zipReq(method, public.ZipRequest{Calls: []string{f.public[1]},
				Conversations: []public.ZipConversation{{Name: "Structure fire", Note: "A note", Calls: []string{id, f.public[0]}}}})
		}},
		// The only loose call, beside a conversation: left out, it leaves
		// the zip one conversation's, named for it.
		{"loose beside a conversation", func(f *a10World, id string) *http.Request {
			return f.zipReq(method, public.ZipRequest{Calls: []string{id},
				Conversations: []public.ZipConversation{{Name: "Structure fire", Calls: f.public}}})
		}},
	}
	if method == "GET" {
		probes = append(probes,
			a10Probe{"a range", func(f *a10World, id string) *http.Request {
				r := f.zipReq(method, public.ZipRequest{Calls: []string{id}})
				r.Header.Set("Range", "bytes=100-")
				return r
			}},
			a10Probe{"HEAD", func(f *a10World, id string) *http.Request {
				return f.zipReq("HEAD", public.ZipRequest{Calls: []string{id}})
			}})
	}
	return probes
}

type a10Probe struct {
	name string
	req  func(f *a10World, id string) *http.Request
}

// a10World is the fixture A10 runs against: talkgroup 1003 (hidden) with 3
// recordings, beside public calls and calls unavailable for every other
// reason.
type a10World struct {
	e      *env
	public []string // on 1001
	// unavailable names every way a call can be unavailable; each must
	// answer exactly as deleted does.
	unavailable map[string]string
	callName    map[string]string // unavailable, inverted
	deleted     string
	secrets     []string // nothing public may contain these
	secretAudio [][]byte
	// For recent calls' probes: each call's start time and unit, and the
	// talkgroup a probe for it names.
	at    map[string]time.Time
	unit  map[string]int64
	names map[string]string
	// For unit search's probes: the alias of each call's unit, which is
	// heard on that call alone ("Callsign PP" for the call stored with
	// seed 'p'), and of the range alias of its unit and the next
	// ("Fleet PP", unitSpan), heard on that call alone too.
	alias map[string]string
	fleet map[string]string
	// For the artwork route's probes: the picture path a probe for a call
	// asks for, by the talkgroup it names (names): 1001's picture, hidden
	// 1003's own and ignored 1005's own, else a key no picture has.
	artwork map[string]string
}

// unitSpan is the range alias's radio IDs for a call's unit: its ten.
func unitSpan(u int64) string { return fmt.Sprintf("%d-%d", u, u+9) }

func (f *a10World) req(method, path, body string) *http.Request {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r, err := http.NewRequest(method, f.e.srv.URL+path, rd)
	if err != nil {
		panic(err)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	return r
}

func newA10World(t *testing.T) *a10World {
	t.Helper()
	e := newEnv(t)
	_, key := e.recorder(t)
	f := &a10World{e: e, unavailable: map[string]string{}}
	n := int64(100)
	f.at, f.unit, f.names, f.alias = map[string]time.Time{}, map[string]int64{}, map[string]string{}, map[string]string{}
	f.fleet = map[string]string{}
	// Each call starts a second after the one before and has units of its
	// own, so a time range, a unit or a range of units can hold just one
	// call: its unit (70000 + 10n, with an alias of its own) and the next
	// (with none), in a range alias of the call's own of ten radio IDs.
	store1 := func(tg int32, patched []int32, seed byte) string {
		t.Helper()
		n++
		audio := oggBytes(seed)
		m := recording(cp.CallID{CallNum: n, StartTime: 1764000100 + n}, audio)
		m.Talkgroup, m.PatchedTalkgroups = tg, patched
		m.StartTimeMS, m.StopTimeMS = (1764000100+n)*1000, (1764000100+n)*1000+900
		u := 70000 + 10*n
		m.Transmissions = []cp.RecordingTransmission{{Unit: uint32(u), OffsetMS: 0, DurationMS: 400},
			{Unit: uint32(u + 1), OffsetMS: 500, DurationMS: 400}}
		code, resp := e.upload(t, key, m, audio)
		if code != 201 {
			t.Fatalf("upload on %d: %d %+v", tg, code, resp)
		}
		f.at[resp.CallID] = time.UnixMilli(m.StartTimeMS).UTC()
		f.unit[resp.CallID] = u
		f.alias[resp.CallID] = fmt.Sprintf("Callsign %c%c", seed-32, seed-32)
		f.fleet[resp.CallID] = fmt.Sprintf("Fleet %c%c", seed-32, seed-32)
		return resp.CallID
	}
	f.public = []string{store1(1001, []int32{1002}, 'p'), store1(1001, nil, 'q')}
	for i, seed := range []byte{'h', 'i', 'j'} {
		f.unavailable[fmt.Sprintf("hidden 1003 #%d", i+1)] = store1(1003, nil, seed)
		f.secretAudio = append(f.secretAudio, oggBytes(seed)[:40])
	}
	f.unavailable["1001 patched with hidden 1003"] = store1(1001, []int32{1003}, 'k')
	f.secretAudio = append(f.secretAudio, oggBytes('k')[:40])
	// A stored call that's now ignored: patched with 1005, which is
	// listed as ignored after the call was stored (R16, R30).
	f.unavailable["1001 patched with 1005, since ignored"] = store1(1001, []int32{1005}, 'm')
	f.secretAudio = append(f.secretAudio, oggBytes('m')[:40])
	e.mustAdmin(t, "PUT", fmt.Sprintf("/systems/%d/talkgroups/1005", e.sys),
		map[string]any{"label": "SECRET 5", "name": "Covert ops", "tag": "other", "state": "ignored"}, 201)
	// A call on 1006, delayed 5 minutes, which the clock below keeps
	// within its delay (R23).
	e.mustAdmin(t, "PUT", fmt.Sprintf("/systems/%d/talkgroups/1006", e.sys),
		map[string]any{"label": "DLY 6", "name": "Delayed six", "tag": "dispatch", "delay_minutes": 5}, 201)
	f.unavailable["delayed 1006, within its delay"] = store1(1006, nil, 'r')
	f.secretAudio = append(f.secretAudio, oggBytes('r')[:40])
	f.unavailable["never stored"] = "6f1d2c3b-4a59-4e8f-9d7c-0b1a2c3d4e5f"
	f.unavailable["not a call ID"] = "1003"

	// Deleted, as retention deletes a call: its row and its file.
	f.deleted = store1(1001, nil, 'd')
	var path string
	if err := e.st.Pool.QueryRow(context.Background(),
		`DELETE FROM calls WHERE id = $1::uuid RETURNING recording_path`, f.deleted).Scan(&path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(e.dir, filepath.FromSlash(path))); err != nil {
		t.Fatal(err)
	}

	// Hidden 1003 and ignored 1005 have fireground channel numbers and a
	// group of their own, which no public talkgroup is in.
	for tg, n := range map[int]int{1003: 43, 1005: 45} {
		e.mustAdmin(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/%d", e.sys, tg),
			map[string]any{"fireground_channel": n, "groups": []string{"Covert group"}}, 200)
	}

	// Each call ended 0.9 s after it started, the last (the deleted one) at
	// call n's; a minute later, 1006's is still within its delay.
	e.clock.set(time.UnixMilli((1764000100+n)*1000 + 900).Add(time.Minute))

	// What recent calls' probes name for each call: its talkgroup, or for
	// a call patched with a hidden or ignored one, that one. A deleted
	// call's and the others' name one that doesn't exist, 4711, which each
	// hidden or ignored talkgroup, and delayed 1006 within its delay, must
	// answer exactly as.
	for _, id := range f.public {
		f.names[id] = "1001"
	}
	for k, id := range f.unavailable {
		switch {
		case strings.Contains(k, "1006"):
			f.names[id] = "1006"
		case strings.Contains(k, "1005"):
			f.names[id] = "1005"
		case strings.Contains(k, "1003"):
			f.names[id] = "1003"
		default:
			f.names[id] = "4711"
			// A time and units no call has, after every call: a unit
			// with an alias and a range alias, never heard.
			f.at[id], f.unit[id] = time.Unix(1764000100+200, 0).UTC(), 69990
			f.alias[id], f.fleet[id] = "Callsign ZZ", "Fleet ZZ"
		}
	}
	f.names[f.deleted] = "4711"

	// Every call's unit has an alias of its own, and its range one too
	// (R26). A unit heard only on an unavailable call must be found by
	// neither its alias nor its ID, nor a range whose radios are heard only
	// there by its alias or its radio IDs (ADR 0019); each must answer as
	// 69990 and its range, never heard, and the deleted call's, whose
	// transmissions went with it.
	units := map[int64][2]string{}
	for id, u := range f.unit {
		units[u] = [2]string{f.alias[id], f.fleet[id]}
	}
	for u, alias := range units {
		e.mustAdmin(t, "PUT", fmt.Sprintf("/systems/%d/units/%d", e.sys, u), map[string]any{"alias": alias[0]}, 201)
		e.mustAdmin(t, "PUT", fmt.Sprintf("/systems/%d/units/%s", e.sys, unitSpan(u)), map[string]any{"alias": alias[1]}, 201)
	}

	// Hidden 1003 and ignored 1005 have pictures of their own, and their
	// group has one (ADR 0061): none may be served, or named, publicly.
	art := artworkProbes(t, f)

	f.secrets = []string{"1003", "1005", "Admin", "ADMIN", `"admin"`, "Covert ops", "SECRET 5", "Covert group"}
	f.secrets = append(f.secrets, art...)
	f.callName = map[string]string{}
	for k, id := range f.unavailable {
		f.callName[id] = k
		if !strings.HasPrefix(k, "never") && !strings.HasPrefix(k, "not") {
			f.secrets = append(f.secrets, id, f.alias[id], f.fleet[id])
		}
	}
	return f
}

// answer is everything a response says: status, headers (but Date) and
// body.
type answer struct {
	status int
	header http.Header
	body   []byte
}

func (a answer) String() string {
	var keys []string
	for k := range a.header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	fmt.Fprintf(&b, "%d\n", a.status)
	for _, k := range keys {
		fmt.Fprintf(&b, "%s: %s\n", k, strings.Join(a.header[k], ", "))
	}
	fmt.Fprintf(&b, "\n%q", a.body)
	return b.String()
}

func do(t *testing.T, r *http.Request) answer {
	t.Helper()
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	h := resp.Header.Clone()
	h.Del("Date")
	return answer{status: resp.StatusCode, header: h, body: b}
}

// leaks reports what of the hidden talkgroup an answer gives away. Public
// call IDs are random, so they're blanked first: one may contain "1003".
func (f *a10World) leaks(a answer) []string {
	text := a.String()
	raw := string(a.body)
	for _, id := range f.public {
		text = strings.ReplaceAll(text, id, "<public call>")
		raw = strings.ReplaceAll(raw, id, "<public call>")
	}
	// The app's own files are chrome, not data (appChrome). text has the
	// body quoted, so a file is blanked there in its quoted form.
	for _, c := range appChrome() {
		q := strconv.Quote(c)
		text = strings.ReplaceAll(text, q[1:len(q)-1], "<the app's file>")
		raw = strings.ReplaceAll(raw, c, "<the app's file>")
	}
	var out []string
	for _, s := range f.secrets {
		if strings.Contains(text, s) || strings.Contains(raw, s) {
			out = append(out, s)
		}
	}
	for _, s := range f.secretAudio {
		if bytes.Contains(a.body, s) {
			out = append(out, "hidden audio")
		}
	}
	return out
}

// TestA10CheckScope: the literal check passes the app's own files, which
// carry the admin menu's "Admin" (R84; ADR 0027), and still fails any data
// answer, page or file that holds 1003's name or its audio beside them.
func TestA10CheckScope(t *testing.T) {
	f := &a10World{secrets: []string{"1003", "Admin", "ADMIN", `"admin"`}, secretAudio: [][]byte{[]byte("OggS-1003")}}
	script := string(appBuild["_app/immutable/start.js"].Data)
	shell := string(appBuild["index.html"].Data)
	if !strings.Contains(script, `"Admin"`) {
		t.Fatal("the stand-in build has no admin menu to scope out")
	}
	js := http.Header{"Content-Type": {"text/javascript"}}
	for _, c := range []struct {
		why  string
		body string
		want []string
	}{
		{"the app's script, with the admin menu", script, nil},
		{"the shell page", shell, nil},
		{"a data answer naming 1003", `{"talkgroups":[{"id":1003,"name":"Admin"}]}`, []string{"1003", "Admin"}},
		{"its label", `{"label":"ADMIN"}`, []string{"ADMIN"}},
		{"the app's script with 1003's name after it", script + `{"name":"Admin"}`, []string{"Admin"}},
		{"part of the app's script", script[:len(script)-2], []string{"Admin", `"admin"`}},
		{"a page with 1003's name in its preview", strings.Replace(shell, "</head>", `<meta property="og:title" content="Admin" /></head>`, 1), []string{"Admin"}},
		{"1003's audio beside the script", script + "OggS-1003", []string{"1003", "hidden audio"}},
	} {
		if got := f.leaks(answer{status: 200, header: js, body: []byte(c.body)}); !slices.Equal(got, c.want) {
			t.Errorf("%s: leaks %q, want %q", c.why, got, c.want)
		}
	}
}

// TestIntegrationA10 is SPEC.md A10 for storage and the API (M1): with 1003
// hidden and 3 recordings on it, no public endpoint returns 1003, its name
// or its audio, and its calls answer exactly as a deleted call does.
func TestIntegrationA10(t *testing.T) {
	f := newA10World(t)

	// Every public, page and app route the server mounts is in the harness,
	// and every route in the harness is mounted.
	var mounted, probed []string
	for _, r := range f.e.api.Routes() {
		if r.Kind == server.PublicRoute || r.Kind == server.AppRoute || r.Kind == server.PageRoute {
			mounted = append(mounted, r.Pattern)
		}
	}
	for p := range a10Probes {
		probed = append(probed, p)
	}
	// The live feed's probes are listeners (a10_live_test.go).
	for p := range a10LiveProbes {
		probed = append(probed, p)
	}
	slices.Sort(mounted)
	slices.Sort(probed)
	if len(mounted) == 0 || !slices.Equal(mounted, probed) {
		t.Fatalf("public, page and app routes %q, A10 probes %q: every one needs probes", mounted, probed)
	}

	for _, route := range probed {
		if _, ok := a10LiveProbes[route]; ok {
			continue // TestIntegrationA10Live
		}
		for _, p := range a10Probes[route] {
			t.Run(route+"/"+p.name, func(t *testing.T) {
				// The probe works: a public call is served.
				pub := do(t, p.req(f, f.public[0]))
				if pub.status/100 != 2 {
					t.Errorf("a public call: %s", pub)
				}
				if l := f.leaks(pub); len(l) != 0 {
					t.Errorf("a public call's answer leaks %q:\n%s", l, pub)
				}
				gone := do(t, p.req(f, f.deleted))
				if l := f.leaks(gone); len(l) != 0 {
					t.Errorf("a deleted call's answer leaks %q:\n%s", l, gone)
				}
				for why, id := range f.unavailable {
					got := do(t, p.req(f, id))
					if got.String() != gone.String() {
						t.Errorf("%s answers\n%s\nbut a deleted call answers\n%s", why, got, gone)
					}
					if l := f.leaks(got); len(l) != 0 {
						t.Errorf("%s leaks %q:\n%s", why, l, got)
					}
				}
			})
		}
	}

	// The live fireground list holds public 1002's 41 alone: hidden 1003's
	// 43 and ignored 1005's 45 aren't there (R124).
	if a := do(t, f.req("GET", public.FiregroundAvailablePath, "")); a.status != 200 ||
		!slices.Equal(decodeJSON[public.FiregroundAvailable](t, a.body).Channels, []int32{41}) {
		t.Errorf("the live fireground list: %s", a)
	}

	// Nothing was deleted to hide them: the admin API still plays every
	// one (R30, R34).
	for why, id := range f.unavailable {
		if strings.HasPrefix(why, "never") || strings.HasPrefix(why, "not") {
			continue
		}
		code, _ := f.e.adminReq(t, "test admin", "GET", "/calls/"+id+"/recording", nil)
		if code != 200 {
			t.Errorf("admin playback of %s = %d, want 200", why, code)
		}
	}
}
