// Package public is the public API: every endpoint a listener, a link
// preview or the phone app reaches without signing in (SPEC.md R32).
//
// Its handlers see the deployment only through the gate (internal/gate).
// This package may not import the store, the database driver or the file
// system (imports_test.go enforces it; its one third-party module is the
// WebSocket library, which reaches no data), and its routes are the only public
// ones the server mounts (internal/server). A new public surface (recent
// calls, the live feed, zips) is added here, on the gate, and to
// the A10 harness (internal/server/a10_test.go), which fails while any public
// route is missing from it.
package public

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/filename"
	"github.com/RIKIKU/RadioArchive/internal/gate"
	"github.com/RIKIKU/RadioArchive/internal/speaker"
)

// Paths of the public API.
const (
	// CallsPath takes a list of call IDs (R67): QUERY, and POST while
	// browsers' support for QUERY is unsettled.
	CallsPath = "/api/v1/calls"
	// RecordingPath is a call's recording, with range requests (R20).
	RecordingPath = "/api/v1/calls/{call}/recording"
	// DownloadPath is a call's recording to save, byte for byte, under its
	// file name (R62, R63; ADR 0014).
	DownloadPath = "/api/v1/calls/{call}/download"
)

// Route is one public endpoint.
type Route struct {
	Pattern string
	Handler http.Handler
	// Limit is the heavy-use limit the server puts in front of it.
	Limit Limit
}

// Limit is which heavy-use limit a public route is under (SPEC.md R71-R73;
// ADR 0036). The server counts and refuses; the route only says which.
// Every route has one: the zero Limit is none, which the server won't mount.
type Limit int

// The limits.
const (
	_ Limit = iota
	// LimitRequests is the public API's requests a minute per client (R73):
	// recent calls and search, call details, single-call downloads, the
	// catalogue, fireground and unit search, and the call link's page.
	LimitRequests
	// LimitPlayback is recording playback's own requests a minute (R73),
	// since seeking makes many.
	LimitPlayback
	// LimitLive is the listener's WebSockets per client and in total (R71).
	LimitLive
	// LimitZip is zips at once per client and in total, and their speed (R72).
	LimitZip
	// LimitStream is speaker streams per client and in total (R141).
	LimitStream
)

// API is the public API.
type API struct {
	g      *gate.Gate
	log    *slog.Logger
	routes []Route
	pages  []Page
	cat    catalogueBody
	avail  availableBody
	loc    *time.Location
	// pagerURL and pagerName are PagerArchive's address and name beside
	// it (R102); both empty standalone.
	pagerURL, pagerName string
	// livePing is how often each listener's socket is pinged (ADR 0074).
	livePing time.Duration
	// speakers are the live calls being played to speakers (ADR 0081), and
	// closing ends their streams, which nothing else would, as the server
	// stops.
	speakers *speaker.Tracks
	closing  context.Context
	// streamStall ends a stream whose speaker takes nothing for this long.
	streamStall time.Duration
}

// Option configures the public API.
type Option func(*API)

// WithLocation sets the deployment's time zone, which downloads are named
// in (R63; default time.Local, which TZ sets). Tests set it.
func WithLocation(loc *time.Location) Option {
	return func(a *API) { a.loc = loc }
}

// WithPagerArchive names PagerArchive beside the radio (R102): its address
// (PAGERARCHIVE_URL) and its name (PAGERARCHIVE_NAME), which the catalogue
// gives the phone app for its app switcher, as the page gives the browser.
// An empty url is standalone, and the catalogue names neither.
func WithPagerArchive(url, name string) Option {
	return func(a *API) {
		if url != "" {
			a.pagerURL, a.pagerName = url, name
		}
	}
}

// WithLivePing sets how often each listener's socket is pinged (LIVE_PING;
// default DefaultLivePing). A listener closes a socket it has heard
// nothing on for 1.5 times this (ADR 0074). Tests shorten it.
func WithLivePing(d time.Duration) Option {
	return func(a *API) {
		if d > 0 {
			a.livePing = d
		}
	}
}

// WithStreamStall sets how long a speaker may take nothing before its
// stream ends (default 10 s). Tests shorten it.
func WithStreamStall(d time.Duration) Option {
	return func(a *API) { a.streamStall = d }
}

// WithClosing ends every speaker stream when ctx does: the server's
// shutdown waits for its requests, and a stream never ends by itself.
func WithClosing(ctx context.Context) Option {
	return func(a *API) {
		if ctx != nil {
			a.closing = ctx
		}
	}
}

// New returns the public API, reading through g.
func New(g *gate.Gate, log *slog.Logger, opts ...Option) *API {
	a := &API{g: g, log: log, loc: time.Local, livePing: DefaultLivePing,
		speakers: speaker.New(log), closing: context.Background(), streamStall: streamWriteTimeout}
	for _, o := range opts {
		o(a)
	}
	a.handle("QUERY "+CallsPath, LimitRequests, a.calls)
	a.handle("POST "+CallsPath, LimitRequests, a.calls)
	a.handle("GET "+RecordingPath, LimitPlayback, a.recording)
	a.handle("GET "+DownloadPath, LimitRequests, a.download)
	a.handle("GET "+ZipPath, LimitZip, a.zipGet)
	a.handle("QUERY "+ZipListPath, LimitZip, a.zipList)
	a.handle("POST "+ZipListPath, LimitZip, a.zipList)
	a.handle("GET "+CataloguePath, LimitRequests, a.catalogue)
	a.handle("GET "+SearchPath, LimitRequests, a.search)
	a.handle("GET "+FiregroundPath, LimitRequests, a.fireground)
	a.handle("GET "+FiregroundsPath, LimitRequests, a.firegrounds)
	a.handle("GET "+FiregroundAvailablePath, LimitRequests, a.firegroundAvailable)
	a.handle("GET "+UnitSearchPath, LimitRequests, a.unitSearch)
	a.handle("GET "+UnitPath, LimitRequests, a.unit)
	a.handle("GET "+ArtworkPath, LimitRequests, a.artwork)
	a.handle("GET "+LivePath, LimitLive, a.live)
	a.handle("GET "+StreamPath, LimitStream, a.stream)
	a.handle("GET "+RecentCallsPath, LimitRequests, a.recentCalls)
	a.handle("QUERY "+RecentCallsPath, LimitRequests, a.recentCallsBody)
	a.handle("POST "+RecentCallsPath, LimitRequests, a.recentCallsBody)
	a.pages = append(a.pages, Page{Pattern: "GET " + CallLinkPath, Preview: a.callPreview})
	return a
}

func (a *API) handle(pattern string, l Limit, h http.HandlerFunc) {
	a.routes = append(a.routes, Route{Pattern: pattern, Handler: h, Limit: l})
}

// Routes are the public API's endpoints, for the server to mount.
func (a *API) Routes() []Route { return a.routes }

// apiError is a refusal's body (R78): a stable code and a message.
type apiError struct {
	Code    string `json:"error"`
	Message string `json:"message"`
}

// unavailable is the one answer for a call the public may not have, and for
// one that never existed (R33, R61): the same status, headers and body.
var unavailable = apiError{Code: "call_unavailable", Message: "This call isn't available."}

func writeJSON(w http.ResponseWriter, code int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		code, b = http.StatusInternalServerError, []byte(`{"error":"internal","message":"Something went wrong."}`)
	}
	writeBody(w, code, append(b, '\n'))
}

// writeBody answers with an encoded JSON body, never cached (R74).
func writeBody(w http.ResponseWriter, code int, b []byte) {
	writeBodyCached(w, code, b, "no-store")
}

// writeBodyCached answers with an encoded JSON body and cacheControl. Only
// the live fireground list is cacheable (R124).
func writeBodyCached(w http.ResponseWriter, code int, b []byte, cacheControl string) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", cacheControl)
	h.Set("Content-Length", fmt.Sprint(len(b)))
	w.WriteHeader(code)
	_, _ = w.Write(b)
}

func (a *API) failed(w http.ResponseWriter, r *http.Request, err error) {
	a.log.Error("public request failed", "method", r.Method, "pattern", r.Pattern, "error", err)
	writeJSON(w, http.StatusInternalServerError, apiError{Code: "internal", Message: "Something went wrong."})
}

// Call details (R61, R67).

// System is a call's system.
type System struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	Name  string `json:"name"`
}

// Talkgroup is a call's talkgroup. Name is what's shown (R24).
type Talkgroup struct {
	ID    int32  `json:"id"`
	Label string `json:"label"`
	Name  string `json:"name"`
	Tag   string `json:"tag"`
}

// Transmission is one unit's key-up, from the call's start.
type Transmission struct {
	Unit int64 `json:"unit"`
	// Alias is the unit's alias in the call's system (R26, R27; ADR 0019),
	// null when it has none, so its ID is shown.
	Alias      *string `json:"alias"`
	OffsetMS   int32   `json:"offset_ms"`
	DurationMS *int32  `json:"duration_ms"`
}

// Recording is where a call's recording plays from.
type Recording struct {
	URL  string `json:"url"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// Call is a call's details.
type Call struct {
	ID                string         `json:"id"`
	System            System         `json:"system"`
	Talkgroup         Talkgroup      `json:"talkgroup"`
	PatchedTalkgroups []int32        `json:"patched_talkgroups"`
	StartedAt         string         `json:"started_at"`
	EndedAt           *string        `json:"ended_at"`
	DurationMS        *int64         `json:"duration_ms"`
	InProgress        bool           `json:"in_progress"`
	Transmissions     []Transmission `json:"transmissions"`
	Recording         *Recording     `json:"recording"`
	// DeletesAt is when retention will delete the call (R64, R88; ADR
	// 0018): the nightly run after its start plus the period in force, so
	// the browser can count down to it without knowing the setting. Low
	// disk may delete it sooner.
	DeletesAt *string `json:"deletes_at"`
	// Artwork is the call's own picture (ADR 0063): a patch's map, when
	// the talkgroups of its patch name two or more regions. Left out
	// otherwise, and the call shows its talkgroup's, from the catalogue.
	Artwork *Artwork `json:"artwork,omitempty"`
}

// CallsRequest is the body of a call list request.
type CallsRequest struct {
	IDs []string `json:"ids"`
}

// CallsResponse lists the available calls among those asked for, in the
// order asked. Unavailable ones are left out (R64, R66).
type CallsResponse struct {
	Calls []Call `json:"calls"`
}

const timeFormat = "2006-01-02T15:04:05.000Z07:00"

func (a *API) calls(w http.ResponseWriter, r *http.Request) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	var in CallsRequest
	if err := dec.Decode(&in); err != nil || dec.Decode(&struct{}{}) != io.EOF {
		writeJSON(w, http.StatusBadRequest, apiError{Code: "invalid_body",
			Message: `The body must be {"ids": [call IDs]}.`})
		return
	}
	if len(in.IDs) > gate.MaxCalls {
		writeJSON(w, http.StatusBadRequest, apiError{Code: "too_many_calls",
			Message: fmt.Sprintf("Ask for at most %d calls at once.", gate.MaxCalls)})
		return
	}
	cs, err := a.g.Calls(r.Context(), in.IDs)
	if err != nil {
		a.failed(w, r, err)
		return
	}
	// Asked even when no call is available, so an answer takes as long
	// whatever the calls named.
	del, err := a.g.Deletion(r.Context())
	if err != nil {
		a.failed(w, r, err)
		return
	}
	out := CallsResponse{Calls: make([]Call, 0, len(cs))}
	for _, c := range cs {
		out.Calls = append(out.Calls, callOf(c, del))
	}
	writeJSON(w, http.StatusOK, out)
}

// callOf is a call's details, with when retention will delete it (del).
func callOf(c gate.Call, del gate.Deletion) Call {
	out := Call{
		ID:                c.ID,
		System:            System(c.System),
		Talkgroup:         Talkgroup(c.Talkgroup),
		PatchedTalkgroups: c.Patched,
		StartedAt:         c.StartedAt.Format(timeFormat),
		InProgress:        c.EndedAt == nil,
		Transmissions:     make([]Transmission, 0, len(c.Transmissions)),
	}
	if c.EndedAt != nil {
		s := c.EndedAt.Format(timeFormat)
		d := c.EndedAt.Sub(c.StartedAt).Milliseconds()
		out.EndedAt, out.DurationMS = &s, &d
	}
	for _, t := range c.Transmissions {
		tx := Transmission{Unit: t.Unit, OffsetMS: t.OffsetMS, DurationMS: t.DurationMS}
		if t.Alias != "" {
			a := t.Alias
			tx.Alias = &a
		}
		out.Transmissions = append(out.Transmissions, tx)
	}
	if c.RecordingSize != nil {
		out.Recording = &Recording{URL: RecordingURL(c.ID), Type: "audio/ogg", Size: *c.RecordingSize}
	}
	if a := c.Artwork; a != nil {
		out.Artwork = &Artwork{URL: ArtworkURL(a.Light), DarkURL: ArtworkURL(a.Dark), Alt: a.Alt}
		if a.Credit != "" {
			cr := a.Credit
			out.Artwork.Credit = &cr
		}
	}
	if t := del(c.StartedAt); t != nil {
		s := t.Format(timeFormat)
		out.DeletesAt = &s
	}
	return out
}

// RecordingURL is the path a call's recording plays from.
func RecordingURL(callID string) string {
	return "/api/v1/calls/" + callID + "/recording"
}

// Recording playback (R20, R74).

func (a *API) recording(w http.ResponseWriter, r *http.Request) {
	rec, err := a.g.Recording(r.Context(), r.PathValue("call"))
	if errors.Is(err, gate.ErrUnavailable) {
		writeJSON(w, http.StatusNotFound, unavailable)
		return
	}
	if err != nil {
		a.failed(w, r, err)
		return
	}
	defer rec.Close()
	rec.Serve(w, r)
}

// DownloadURL is the path a call's recording downloads from.
func DownloadURL(callID string) string {
	return "/api/v1/calls/" + callID + "/download"
}

// Single-call download (R62, R63; ADR 0014): the recording's own answer,
// with range requests and its caching, saved under the call's file name.
// An unavailable call answers exactly as it does for the recording.
func (a *API) download(w http.ResponseWriter, r *http.Request) {
	rec, c, err := a.g.Download(r.Context(), r.PathValue("call"))
	if errors.Is(err, gate.ErrUnavailable) {
		writeJSON(w, http.StatusNotFound, unavailable)
		return
	}
	if err != nil {
		a.failed(w, r, err)
		return
	}
	defer rec.Close()
	name := filename.Call(c.StartedAt, a.loc, c.Talkgroup.Label, c.Talkgroup.ID)
	w.Header().Set("Content-Disposition", filename.Attachment(name))
	rec.Serve(savedAs{w}, r)
}

// DownloadType is a download's media type. Firefox and Safari rename a
// download to the extension they keep for its type (audio/ogg saves as
// .ogx), so the file is sent as bytes to save, under R63's name, .opus
// and all (ADR 0016).
const DownloadType = "application/octet-stream"

// savedAs answers a download's file as DownloadType.
type savedAs struct{ http.ResponseWriter }

func (s savedAs) WriteHeader(code int) {
	if code < 300 {
		s.Header().Set("Content-Type", DownloadType)
	}
	s.ResponseWriter.WriteHeader(code)
}
