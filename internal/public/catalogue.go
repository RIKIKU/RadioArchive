package public

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/gate"
)

// The catalogue, talkgroup search and the fireground lookup (SPEC.md R15,
// R22, R24, R42, R74, R77, R101; ADR 0006). Each reads the gate's
// catalogue, which holds public talkgroups only, and each answer is
// Cache-Control: no-store, so hiding a talkgroup takes effect at the next
// request. The one exception is the live fireground list (R124), cacheable
// for a minute.

// Paths of the catalogue.
const (
	// CataloguePath is every public talkgroup, with their systems, tags and
	// groups, in one response.
	CataloguePath = "/api/v1/catalogue"
	// SearchPath finds talkgroups by name, label, ID or tag: ?q=, which may
	// be empty.
	SearchPath = "/api/v1/catalogue/search"
	// FiregroundPath finds the talkgroup with a fireground channel number.
	FiregroundPath = "/api/v1/fireground/{number}"
	// FiregroundsPath finds the talkgroups with several fireground channel
	// numbers at once: ?n=508&n=540 (ADR 0057).
	FiregroundsPath = "/api/v1/fireground"
	// FiregroundAvailablePath lists the fireground channel numbers live
	// now (R124), for PagerArchive's Listen links. Its literal last segment
	// is more specific than FiregroundPath's {number}, so it's never read
	// as a number.
	FiregroundAvailablePath = "/api/v1/fireground/available"
)

// FiregroundAvailableCache is how long the live fireground list may be
// cached (R124): unlike the catalogue's answers, it's publicly cacheable
// for a minute, as the owner decided, since it holds only numbers of
// talkgroups listeners can already see.
const FiregroundAvailableCache = "public, max-age=60"

// FiregroundURL is the path that looks up a fireground channel number.
func FiregroundURL(number string) string { return "/api/v1/fireground/" + number }

// FiregroundsParam is the several-number lookup's parameter, and
// MaxFiregrounds how many of its values are read: those after are ignored,
// as a fireground link's are (R101).
const (
	FiregroundsParam = "n"
	MaxFiregrounds   = 10
)

// MaxQuery is the longest search query, in bytes.
const MaxQuery = 100

// channelUnavailable is the one answer for a fireground number that names no
// public talkgroup the radio has heard: unknown, hidden, ignored, not a
// number (R33, R101) or not heard within gate.AvailableDays (R124).
var channelUnavailable = apiError{Code: "channel_unavailable", Message: "This channel isn't available."}

// CatalogueSystem is a system, listed only when there are several (R15).
type CatalogueSystem struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	Name  string `json:"name"`
}

// CatalogueTalkgroup is a public talkgroup. Name is what's shown (R24), and
// the label is beside it. LEDColour and Alert are the effective ones (ADR
// 0006), null for none. LED is LEDColour as each look and theme draws it,
// adjusted to reach 3:1 where it has to be (ADR 0062), null when LEDColour
// is. System is its system's ID, given only when there are several systems
// (R15).
type CatalogueTalkgroup struct {
	System            *int64    `json:"system,omitempty"`
	ID                int32     `json:"id"`
	Label             string    `json:"label"`
	Name              string    `json:"name"`
	Tag               string    `json:"tag"`
	Groups            []string  `json:"groups"`
	LEDColour         *string   `json:"led_colour"`
	LED               *gate.LED `json:"led"`
	Alert             *string   `json:"alert"`
	DelayMinutes      int32     `json:"delay_minutes"`
	FiregroundChannel *int32    `json:"fireground_channel"`
	// Quiet: not heard in the quiet window while its system was receiving
	// (R114, ADR 0054). Listeners' lists leave it out; it's here so a
	// client can find it by an exact search, and a listening set naming
	// it keeps it. NotHeardDays is how many whole days it hasn't been
	// heard, given only when it's quiet: at least the window, and the
	// window itself when it's never been heard.
	Quiet        bool `json:"quiet"`
	NotHeardDays int  `json:"not_heard_days,omitempty"`
	// Artwork is the talkgroup's call picture (R118-R121; ADR 0061).
	Artwork Artwork `json:"artwork"`
}

// Artwork is a talkgroup's picture: a square PNG or JPEG, at a URL
// versioned by its content, so it's cached for good (R120). URL is the
// picture in the light theme, DarkURL in the dark: the same URL for an
// uploaded picture, which is one image in both. Alt says what it shows in
// words, "" when the talkgroup's name beside it says it. Credit is the
// map data's licence credit when the picture is a region's map, to show
// where the picture is shown (R121), else null.
type Artwork struct {
	URL     string  `json:"url"`
	DarkURL string  `json:"dark_url"`
	Alt     string  `json:"alt"`
	Credit  *string `json:"credit"`
}

func artworkOf(t gate.CatalogueTalkgroup) Artwork {
	light, dark := t.ArtworkKeys()
	out := Artwork{URL: ArtworkURL(light), DarkURL: ArtworkURL(dark), Alt: t.Picture.Alt}
	if t.Picture.Credit != "" {
		c := t.Picture.Credit
		out.Credit = &c
	}
	return out
}

// Catalogue is GET /api/v1/catalogue: every public talkgroup in the
// catalogue's order (system, then sort order, then ID), and the tags and
// groups they name, in their order. TimeZone is the deployment's (TZ), an
// IANA name, which the browser shows times in (SPEC.md section 13; ADR
// 0016). QuietWindowDays is the quiet window (R114). RetentionDays is the
// retention period in force (R88), so a date picker can offer the days
// recordings can still be on (issue #203); left out when the server doesn't
// know it. Every call's deletes_at already says it to within a day (ADR
// 0018). PagerArchiveURL and PagerArchiveName are PagerArchive's address
// and name beside it (R102), for the phone app's app switcher; both left
// out standalone.
type Catalogue struct {
	TimeZone         string               `json:"time_zone"`
	QuietWindowDays  int                  `json:"quiet_window_days"`
	RetentionDays    int                  `json:"retention_days,omitempty"`
	PagerArchiveURL  string               `json:"pagerarchive_url,omitempty"`
	PagerArchiveName string               `json:"pagerarchive_name,omitempty"`
	Systems          []CatalogueSystem    `json:"systems,omitempty"`
	Tags             []string             `json:"tags"`
	Groups           []string             `json:"groups"`
	Talkgroups       []CatalogueTalkgroup `json:"talkgroups"`
}

// SearchResponse is the talkgroups a search finds, best first. Quiet ones
// are left out unless the query is exactly one's number, name or label, or
// the search asks for them with include_quiet=true (R114).
type SearchResponse struct {
	Systems    []CatalogueSystem    `json:"systems,omitempty"`
	Talkgroups []CatalogueTalkgroup `json:"talkgroups"`
}

// IncludeQuiet is the search's parameter that keeps quiet talkgroups in.
const IncludeQuiet = "include_quiet"

// FiregroundResponse is the talkgroup a fireground channel number names.
type FiregroundResponse struct {
	Systems   []CatalogueSystem  `json:"systems,omitempty"`
	Talkgroup CatalogueTalkgroup `json:"talkgroup"`
}

// FiregroundsResponse is the talkgroups several fireground channel numbers
// name: one for each number a public talkgroup the radio has heard has
// (R124), in the order the numbers were asked, each once. A number that
// names none (unknown, hidden, ignored, not a number or not heard) is
// simply not there, so an answer with one is
// byte for byte the answer without it (R33).
type FiregroundsResponse struct {
	Systems    []CatalogueSystem    `json:"systems,omitempty"`
	Talkgroups []CatalogueTalkgroup `json:"talkgroups"`
}

// FiregroundAvailable is GET /api/v1/fireground/available (R124): the
// fireground channel numbers of public talkgroups the radio has heard
// within gate.AvailableDays of receiving time, in ascending order, and
// when that was worked out (RFC 3339, UTC). A hidden,
// ignored or unknown number is simply not there, so the answer with one is
// byte for byte the answer without it (R33).
type FiregroundAvailable struct {
	Channels []int32 `json:"channels"`
	AsOf     string  `json:"as_of"`
}

// availableBody keeps the live fireground list's encoded answer for the
// catalogue and quiet read it was made from: each request then costs the
// catalogue's generation check and nothing more, until a talkgroup changes
// or quiet is read again (at most every 30 s, or at once when a quiet
// talkgroup is heard).
type availableBody struct {
	mu    sync.Mutex
	of    *gate.Catalogue
	quiet *gate.Quiet
	body  []byte
}

// zoneName is a time zone's IANA name. Go names the zone TZ set "Local", so
// the binary loads TZ by name (cmd/radioarchive); a zone still called Local
// is one no TZ named, which is UTC in the image.
func zoneName(loc *time.Location) string {
	if loc == nil || loc.String() == "Local" || loc.String() == "" {
		return "UTC"
	}
	return loc.String()
}

// catalogueBody keeps the last catalogue's encoded answer, so the same
// catalogue isn't encoded again for every request.
type catalogueBody struct {
	mu    sync.Mutex
	of    *gate.Catalogue
	quiet *gate.Quiet
	days  int
	body  []byte
}

func systemsOf(c *gate.Catalogue) []CatalogueSystem {
	if len(c.Systems) < 2 {
		return nil
	}
	out := make([]CatalogueSystem, 0, len(c.Systems))
	for _, s := range c.Systems {
		out = append(out, CatalogueSystem(s))
	}
	return out
}

func talkgroupOf(c *gate.Catalogue, q *gate.Quiet, t gate.CatalogueTalkgroup) CatalogueTalkgroup {
	out := CatalogueTalkgroup{ID: t.ID, Label: t.Label, Name: t.Name, Tag: t.Tag, Groups: t.Groups,
		DelayMinutes: t.DelayMinutes, FiregroundChannel: t.Fireground, Artwork: artworkOf(t)}
	out.Quiet, out.NotHeardDays = q.Of(t)
	if len(c.Systems) > 1 {
		id := t.System.ID
		out.System = &id
	}
	if t.LEDColour != "" {
		s := t.LEDColour
		out.LEDColour = &s
		out.LED = t.LED
	}
	if t.Alert != "" {
		s := t.Alert
		out.Alert = &s
	}
	return out
}

func talkgroupsOf(c *gate.Catalogue, q *gate.Quiet, ts []gate.CatalogueTalkgroup) []CatalogueTalkgroup {
	out := make([]CatalogueTalkgroup, 0, len(ts))
	for _, t := range ts {
		out = append(out, talkgroupOf(c, q, t))
	}
	return out
}

// catalogueAndQuiet reads the catalogue and which of its talkgroups are
// quiet.
func (a *API) catalogueAndQuiet(r *http.Request) (*gate.Catalogue, *gate.Quiet, error) {
	c, err := a.g.Catalogue(r.Context())
	if err != nil {
		return nil, nil, err
	}
	q, err := a.g.Quiet(r.Context())
	if err != nil {
		return nil, nil, err
	}
	return c, q, nil
}

func (a *API) catalogue(w http.ResponseWriter, r *http.Request) {
	c, q, err := a.catalogueAndQuiet(r)
	if err != nil {
		a.failed(w, r, err)
		return
	}
	days, err := a.g.RetentionDays(r.Context())
	if err != nil {
		a.failed(w, r, err)
		return
	}
	a.cat.mu.Lock()
	defer a.cat.mu.Unlock()
	if a.cat.of != c || a.cat.quiet != q || a.cat.days != days {
		b, err := json.Marshal(Catalogue{TimeZone: zoneName(a.loc), QuietWindowDays: q.WindowDays, RetentionDays: days,
			PagerArchiveURL: a.pagerURL, PagerArchiveName: a.pagerName,
			Systems: systemsOf(c), Tags: c.Tags, Groups: c.Groups, Talkgroups: talkgroupsOf(c, q, c.Talkgroups)})
		if err != nil {
			a.failed(w, r, err)
			return
		}
		a.cat.of, a.cat.quiet, a.cat.days, a.cat.body = c, q, days, append(b, '\n')
	}
	writeBody(w, http.StatusOK, a.cat.body)
}

func (a *API) search(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	if len(query) > MaxQuery {
		writeJSON(w, http.StatusBadRequest, apiError{Code: "query_too_long",
			Message: fmt.Sprintf("Search for at most %d characters.", MaxQuery)})
		return
	}
	include := false
	switch v := r.URL.Query().Get(IncludeQuiet); v {
	case "", "false":
	case "true":
		include = true
	default:
		writeJSON(w, http.StatusBadRequest, apiError{Code: "invalid_" + IncludeQuiet,
			Message: IncludeQuiet + " must be true or false."})
		return
	}
	c, q, err := a.catalogueAndQuiet(r)
	if err != nil {
		a.failed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, SearchResponse{Systems: systemsOf(c),
		Talkgroups: talkgroupsOf(c, q, q.Shown(query, c.Search(query), include))})
}

func (a *API) fireground(w http.ResponseWriter, r *http.Request) {
	c, q, err := a.catalogueAndQuiet(r)
	if err != nil {
		a.failed(w, r, err)
		return
	}
	t, err := c.FiregroundAvailable(q, r.PathValue("number"))
	if errors.Is(err, gate.ErrChannelUnavailable) {
		writeJSON(w, http.StatusNotFound, channelUnavailable)
		return
	}
	if err != nil {
		a.failed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, FiregroundResponse{Systems: systemsOf(c), Talkgroup: talkgroupOf(c, q, t)})
}

// firegroundAvailable lists the fireground channels live now (R124). It's
// public, needs no sign-in or token, and may be cached for a minute.
func (a *API) firegroundAvailable(w http.ResponseWriter, r *http.Request) {
	c, q, err := a.catalogueAndQuiet(r)
	if err != nil {
		a.failed(w, r, err)
		return
	}
	a.avail.mu.Lock()
	defer a.avail.mu.Unlock()
	if a.avail.of != c || a.avail.quiet != q {
		b, err := json.Marshal(FiregroundAvailable{Channels: c.FiregroundsAvailable(q),
			AsOf: q.At.UTC().Format(time.RFC3339)})
		if err != nil {
			a.failed(w, r, err)
			return
		}
		a.avail.of, a.avail.quiet, a.avail.body = c, q, append(b, '\n')
	}
	writeBodyCached(w, http.StatusOK, a.avail.body, FiregroundAvailableCache)
}

// firegrounds looks up the first MaxFiregrounds values of ?n=, each read
// as the one-number lookup reads it, in one request, so a link naming 10
// channels costs one of the listener's requests, not 10 (R73). It always
// answers 200, with no talkgroups when none is available.
func (a *API) firegrounds(w http.ResponseWriter, r *http.Request) {
	c, q, err := a.catalogueAndQuiet(r)
	if err != nil {
		a.failed(w, r, err)
		return
	}
	ns := r.URL.Query()[FiregroundsParam]
	if len(ns) > MaxFiregrounds {
		ns = ns[:MaxFiregrounds]
	}
	out := FiregroundsResponse{Systems: systemsOf(c), Talkgroups: []CatalogueTalkgroup{}}
	seen := map[int32]bool{}
	for _, s := range ns {
		n, ok := gate.ParseFireground(s)
		if !ok || seen[n] {
			continue
		}
		seen[n] = true
		t, err := c.FiregroundAvailable(q, s)
		if errors.Is(err, gate.ErrChannelUnavailable) {
			continue
		}
		if err != nil {
			a.failed(w, r, err)
			return
		}
		out.Talkgroups = append(out.Talkgroups, talkgroupOf(c, q, t))
	}
	writeJSON(w, http.StatusOK, out)
}
