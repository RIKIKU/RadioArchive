package server_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/gate"
	"github.com/RIKIKU/RadioArchive/internal/public"
	"github.com/RIKIKU/RadioArchive/internal/server"
)

// A patched call's own picture (ADR 0063): one map of every region its
// patch's public talkgroups name, carried on the call, served by its key,
// after a restart too.
func TestIntegrationPatchArtwork(t *testing.T) {
	e := newEnv(t)
	// One recorder for the stored calls and the live ones, so they're of
	// the one system, e.sys.
	rec := e.liveRecorder(t)
	key := rec.key
	regions, err := os.ReadFile("../artwork/testdata/regions.geojson")
	if err != nil {
		t.Fatal(err)
	}
	if code, b, _ := e.raw(t, "PUT", "/regions", regions); code != 200 {
		t.Fatalf("the regions: %d %s", code, b)
	}
	e.mustAdmin(t, "PATCH", "/regions", map[string]any{"credit": "Map data: made up, CC BY 4.0"}, 200)
	tg := func(id int32) string { return fmt.Sprintf("/systems/%d/talkgroups/%d", e.sys, id) }
	e.mustAdmin(t, "PATCH", tg(1001), map[string]any{"region": "District 8"}, 200)

	// 1002 names no region yet: one region, so the call shows its
	// talkgroup's picture, as before.
	patched, _ := e.storeCall(t, key, 1, 1001, []int32{1002})
	alone, _ := e.storeCall(t, key, 2, 1001, nil)
	for _, c := range e.publicCalls(t, patched, alone) {
		if c.Artwork != nil {
			t.Errorf("%s has its own picture with one region: %+v", c.ID, c.Artwork)
		}
	}

	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"region": "District 3"}, 200)
	got := e.publicCalls(t, patched, alone)
	if len(got) != 2 || got[1].Artwork != nil {
		t.Fatalf("the unpatched call: %+v", got)
	}
	a := got[0].Artwork
	if a == nil || a.Alt != "Map of District 3 and District 8" || a.Credit == nil || *a.Credit != "Map data: made up, CC BY 4.0" ||
		a.URL == a.DarkURL || len(a.URL) != len(public.ArtworkURL(neverKey)) {
		t.Fatalf("the patched call's picture: %+v", a)
	}
	light := fetchPNG(t, e.srv.URL+a.URL)
	if dark := fetchPNG(t, e.srv.URL+a.DarkURL); bytes.Equal(light, dark) {
		t.Error("the patch map is the same in both themes")
	}
	// Its key isn't the talkgroup's map's.
	if x, _ := e.catalogueTalkgroup(t, 1001); x.Artwork.URL == a.URL {
		t.Error("the patch map is 1001's own map")
	}

	// A restart: a new gate and API over the same database serve the key
	// before any call has been asked for.
	log := slog.New(slog.DiscardHandler)
	g := gate.New(e.st, e.dir, log)
	api := server.New(e.st, log, server.WithPublic(public.New(g, log)))
	restarted := httptest.NewServer(api)
	defer restarted.Close()
	if b := fetchPNG(t, restarted.URL+a.URL); !bytes.Equal(b, light) {
		t.Error("after a restart the patch map isn't the same picture")
	}

	// The live feed carries it too.
	l := e.listen(t, []any{1001, 1002}, nil)
	now := time.Now().UnixMilli()
	_, live := rec.start(1001, []int32{1002}, 5001, now)
	ev := l.wait("the patched call's start", isEvent(gate.TypeCallStart, live))
	if ev.Artwork == nil || ev.Artwork.URL != a.URL || ev.Artwork.DarkURL != a.DarkURL || ev.Artwork.Alt != a.Alt {
		t.Errorf("the live call's picture: %+v, want %+v", ev.Artwork, a)
	}
	_, unpatched := rec.start(1001, nil, 5001, now+2000)
	if ev := l.wait("the unpatched call's start", isEvent(gate.TypeCallStart, unpatched)); ev.Artwork != nil {
		t.Errorf("the unpatched live call has its own picture: %+v", ev.Artwork)
	}

	// A region no public talkgroup names any more: the key isn't served,
	// as one that never was.
	e.mustAdmin(t, "PATCH", tg(1002), map[string]any{"region": nil}, 200)
	_, never, _ := fetch(t, e.srv.URL+public.ArtworkURL(neverKey))
	if code, b, _ := fetch(t, e.srv.URL+a.URL); code != 404 || !bytes.Equal(b, never) {
		t.Errorf("a patch map of a region no talkgroup names = %d %s", code, b)
	}
	if got := e.publicCalls(t, patched); len(got) != 1 || got[0].Artwork != nil {
		t.Errorf("with one region left, the call's picture: %+v", got)
	}
}

func fetchPNG(t *testing.T, url string) []byte {
	t.Helper()
	code, b, h := fetch(t, url)
	if code != 200 || h.Get("Content-Type") != "image/png" || h.Get("Cache-Control") != "private, max-age=31536000, immutable" ||
		!bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Fatalf("GET %s = %d %s %q", url, code, h.Get("Content-Type"), h.Get("Cache-Control"))
	}
	return b
}
