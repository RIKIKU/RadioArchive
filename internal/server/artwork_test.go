package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/artwork"
	"github.com/RIKIKU/RadioArchive/internal/public"
	"github.com/RIKIKU/RadioArchive/internal/server"
)

// Call artwork (SPEC.md R118-R123, A52-A54; ADR 0061).

// testPicture is a made-up square PNG of a colour, half see-through so
// it's kept as a PNG.
func testPicture(t *testing.T, side int, c color.NRGBA) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// raw calls the admin API as an admin with a body as it is.
func (e *env) raw(t *testing.T, method, path string, body []byte) (int, []byte, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+server.AdminPath+path, bytes.NewReader(body))
	req.Header.Set("X-Test-Admin", "test admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header
}

// uploadPicture uploads a picture, and answers what the server kept.
func (e *env) uploadPicture(t *testing.T, path string, pic []byte) server.ArtworkUpload {
	t.Helper()
	code, b, _ := e.raw(t, "PUT", path, pic)
	if code != 200 {
		t.Fatalf("PUT %s = %d %s", path, code, b)
	}
	var out server.ArtworkUpload
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *env) groupID(t *testing.T, name string) int64 {
	t.Helper()
	var gs []server.Label
	_ = json.Unmarshal(e.mustAdmin(t, "GET", "/groups", nil, 200), &gs)
	for _, g := range gs {
		if g.Name == name {
			return g.ID
		}
	}
	t.Fatalf("no group %q", name)
	return 0
}

// catalogueTalkgroup is a talkgroup as the public catalogue gives it.
func (e *env) catalogueTalkgroup(t *testing.T, id int32) (public.CatalogueTalkgroup, bool) {
	t.Helper()
	resp, err := http.Get(e.srv.URL + public.CataloguePath)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var c public.Catalogue
	if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
		t.Fatal(err)
	}
	for _, x := range c.Talkgroups {
		if x.ID == id {
			return x, true
		}
	}
	return public.CatalogueTalkgroup{}, false
}

// neverKey is a key no picture has.
const neverKey = "0123456789abcdef0123456789abcdef"

// artworkProbes gives hidden 1003 and ignored 1005 pictures of their own,
// and their Covert group one, and readies the artwork probes' paths. It
// answers what no public answer may name: the pictures' IDs and keys.
func artworkProbes(t *testing.T, f *a10World) []string {
	t.Helper()
	e := f.e
	own := func(tg int, c color.NRGBA) string {
		return e.uploadPicture(t, fmt.Sprintf("/systems/%d/talkgroups/%d/artwork", e.sys, tg), testPicture(t, 80, c)).Image.ID
	}
	id1003 := own(1003, color.NRGBA{200, 0, 0, 128})
	id1005 := own(1005, color.NRGBA{0, 200, 0, 128})
	idGroup := e.uploadPicture(t, fmt.Sprintf("/groups/%d/artwork", e.groupID(t, "Covert group")), testPicture(t, 80, color.NRGBA{0, 0, 200, 128})).Image.ID
	key := func(id string) string { return artwork.Picture{Kind: artwork.Own, Image: id}.Key(artwork.Light) }
	pub, ok := e.catalogueTalkgroup(t, 1001)
	if !ok {
		t.Fatal("1001 isn't in the catalogue")
	}
	f.artwork = map[string]string{"1001": pub.Artwork.URL, "1003": public.ArtworkURL(key(id1003)),
		"1005": public.ArtworkURL(key(id1005))}
	return []string{id1003, id1005, idGroup, key(id1003), key(id1005), key(idGroup)}
}

// pictureOf is the picture path a probe for a call asks for.
func (f *a10World) pictureOf(id string) string {
	if p, ok := f.artwork[f.names[id]]; ok {
		return p
	}
	return public.ArtworkURL(neverKey)
}

func fetch(t *testing.T, url string) (int, []byte, http.Header) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header
}

// TestIntegrationArtworkFallback is A52: the talkgroup's own picture,
// else its region's map, else its first group's picture, else its first
// group's initials; each URL versioned by what it shows, cached for good,
// and never blank.
func TestIntegrationArtworkFallback(t *testing.T) {
	e := newEnv(t)
	e.recorder(t)
	tg := fmt.Sprintf("/systems/%d/talkgroups/1001", e.sys)
	e.mustAdmin(t, "PATCH", tg, map[string]any{"groups": []string{"North", "Example Fire Service"}}, 200)
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/groups/%d", e.groupID(t, "North")), map[string]any{"led_colour": "blue"}, 200)

	pictureOf := func() public.Artwork {
		t.Helper()
		x, ok := e.catalogueTalkgroup(t, 1001)
		if !ok {
			t.Fatal("1001 isn't public")
		}
		return x.Artwork
	}
	served := func(a public.Artwork, wantType string) []byte {
		t.Helper()
		code, b, h := fetch(t, e.srv.URL+a.URL)
		if code != 200 || h.Get("Content-Type") != wantType || h.Get("Cache-Control") != "private, max-age=31536000, immutable" ||
			h.Get("X-Content-Type-Options") != "nosniff" || len(b) == 0 {
			t.Fatalf("GET %s = %d %s %q %q", a.URL, code, h.Get("Content-Type"), h.Get("Cache-Control"), b[:min(len(b), 40)])
		}
		return b
	}

	// 1. Nothing set: a tile of North's initials, on its colour, in each theme.
	tile := pictureOf()
	if tile.URL == tile.DarkURL || tile.Alt != "" || tile.Credit != nil {
		t.Fatalf("the tile: %+v", tile)
	}
	served(tile, "image/png")
	if code, _, _ := fetch(t, e.srv.URL+tile.DarkURL); code != 200 {
		t.Fatal("the dark tile isn't served")
	}

	// 2. The group with a picture.
	logo := e.uploadPicture(t, fmt.Sprintf("/groups/%d/artwork", e.groupID(t, "Example Fire Service")), testPicture(t, 600, color.NRGBA{10, 20, 30, 200}))
	if logo.Image.Size != 600 || logo.Image.ContentType != "image/png" || len(logo.Notes) != 0 {
		t.Fatalf("the logo kept: %+v", logo)
	}
	got := pictureOf()
	if got.URL != got.DarkURL || got.Alt != "Example Fire Service logo" || got.URL == tile.URL {
		t.Fatalf("the logo: %+v", got)
	}
	_, kept, _ := e.raw(t, "GET", fmt.Sprintf("/groups/%d/artwork", e.groupID(t, "Example Fire Service")), nil)
	if b := served(got, "image/png"); !bytes.Equal(b, kept) {
		t.Fatal("the logo served isn't the one kept")
	}
	// The tile's URL is no longer any talkgroup's: not served.
	if code, b, _ := fetch(t, e.srv.URL+tile.URL); code != 404 || !strings.Contains(string(b), "artwork_unavailable") {
		t.Errorf("an old key = %d %s", code, b)
	}

	// 3. Its region, with the regions' credit.
	regions, err := os.ReadFile("../artwork/testdata/regions.geojson")
	if err != nil {
		t.Fatal(err)
	}
	if code, b, _ := e.raw(t, "PUT", "/regions", regions); code != 200 {
		t.Fatalf("the regions: %d %s", code, b)
	}
	e.mustAdmin(t, "PATCH", "/regions", map[string]any{"credit": "Map data: made up, CC BY 4.0"}, 200)
	e.mustAdmin(t, "PATCH", tg, map[string]any{"region": "District 8"}, 200)
	mp := pictureOf()
	if mp.URL == mp.DarkURL || mp.Alt != "Map of District 8" || mp.Credit == nil || *mp.Credit != "Map data: made up, CC BY 4.0" {
		t.Fatalf("the map: %+v", mp)
	}
	light, dark := served(mp, "image/png"), []byte(nil)
	if _, dark, _ = fetch(t, e.srv.URL+mp.DarkURL); bytes.Equal(light, dark) {
		t.Error("the map is the same in both themes")
	}
	// A new upload of the regions with other outlines: a new URL.
	moved := strings.Replace(string(regions), "141.0", "141.01", 1)
	if code, b, _ := e.raw(t, "PUT", "/regions", []byte(moved)); code != 200 {
		t.Fatalf("the regions again: %d %s", code, b)
	}
	if again := pictureOf(); again.URL == mp.URL {
		t.Error("new outlines kept the map's URL")
	}

	// 4. Its own.
	own := e.uploadPicture(t, tg+"/artwork", testPicture(t, 300, color.NRGBA{250, 0, 0, 255}))
	if own.Image.ContentType != "image/jpeg" || own.Talkgroup == nil || own.Talkgroup.Artwork == nil {
		t.Fatalf("its own, kept: %+v", own)
	}
	got = pictureOf()
	if got.URL != got.DarkURL || got.Alt != "" {
		t.Fatalf("its own: %+v", got)
	}
	served(got, "image/jpeg")

	// Hidden: its own picture isn't served, as a key that never was.
	e.mustAdmin(t, "PATCH", tg, map[string]any{"state": "hidden"}, 200)
	_, never, _ := fetch(t, e.srv.URL+public.ArtworkURL(neverKey))
	if code, b, _ := fetch(t, e.srv.URL+got.URL); code != 404 || !bytes.Equal(b, never) {
		t.Errorf("a hidden talkgroup's picture = %d %s", code, b)
	}
	if code, _, _ := fetch(t, e.srv.URL+public.ArtworkURL("not-a-key")); code != 404 {
		t.Errorf("a malformed key = %d", code)
	}

	// The admin still sees it, and why.
	var p server.Picture
	_ = json.Unmarshal(e.mustAdmin(t, "GET", tg+"/picture", nil, 200), &p)
	if p.Kind != "talkgroup" || !strings.HasSuffix(p.URL, "/picture/light") {
		t.Fatalf("the admin's picture: %+v", p)
	}
	if code, b, h := e.raw(t, "GET", tg+"/picture/dark", nil); code != 200 || h.Get("Cache-Control") != "no-store" || !bytes.HasPrefix(b, []byte{0xff, 0xd8}) {
		t.Errorf("the admin's preview = %d %q", code, h.Get("Cache-Control"))
	}
	// Taking it away leaves the map; the image no one has goes.
	e.mustAdmin(t, "DELETE", tg+"/artwork", nil, 200)
	_ = json.Unmarshal(e.mustAdmin(t, "GET", tg+"/picture", nil, 200), &p)
	if p.Kind != "region" || p.Credit == nil {
		t.Errorf("after removing its own: %+v", p)
	}
	var n int
	if err := e.st.Pool.QueryRow(t.Context(), `SELECT count(*) FROM artwork`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d pictures kept, want the logo alone (%v)", n, err)
	}
}

// TestIntegrationArtworkUploads: what an upload takes and refuses, and
// what its answer says.
func TestIntegrationArtworkUploads(t *testing.T) {
	e := newEnv(t)
	e.recorder(t)
	tg := fmt.Sprintf("/systems/%d/talkgroups/1002/artwork", e.sys)
	svg, err := os.ReadFile("../artwork/testdata/logo.svg")
	if err != nil {
		t.Fatal(err)
	}
	up := e.uploadPicture(t, tg, svg)
	if up.Image.Format != "svg" || up.Image.ContentType != "image/png" || up.Image.Size != artwork.MaxSide {
		t.Errorf("an SVG: %+v", up.Image)
	}
	small := e.uploadPicture(t, tg, testPicture(t, 100, color.NRGBA{1, 2, 3, 100}))
	if len(small.Notes) != 1 || !strings.Contains(small.Notes[0], "512") {
		t.Errorf("a small picture's notes %q", small.Notes)
	}
	for _, c := range []struct {
		body []byte
		code int
		err  string
	}{
		{[]byte("GIF89a......"), 415, "artwork_unsupported"},
		{[]byte("<html><script>alert(1)</script></html>"), 415, "artwork_unsupported"},
		{append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 100)...), 422, "artwork_unreadable"},
		{make([]byte, artwork.MaxUploadBytes+1), 413, "artwork_too_big"},
	} {
		code, b, _ := e.raw(t, "PUT", tg, c.body)
		if code != c.code || !strings.Contains(string(b), c.err) {
			t.Errorf("%q: %d %s, want %d %s", c.body[:min(12, len(c.body))], code, b, c.code, c.err)
		}
	}
	if code, _, _ := e.raw(t, "PUT", fmt.Sprintf("/systems/%d/talkgroups/4711/artwork", e.sys), testPicture(t, 64, color.NRGBA{A: 9})); code != 404 {
		t.Errorf("an unknown talkgroup = %d", code)
	}
	// A picture's ID or a region that isn't one.
	e.wantRefusal(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/1002", e.sys), map[string]any{"artwork": strings.Repeat("ab", 32)}, 400, "unknown_artwork")
	e.wantRefusal(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/1002", e.sys), map[string]any{"artwork": "x"}, 400, "invalid_artwork")
	e.wantRefusal(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/1002", e.sys), map[string]any{"region": "Nowhere"}, 400, "unknown_region")
}

// TestIntegrationRegionsAndSuggestions is A53: the regions' upload, their
// maps, and the regions suggested for talkgroups, which the admin
// confirms one at a time.
func TestIntegrationRegionsAndSuggestions(t *testing.T) {
	e := newEnv(t)
	e.recorder(t)
	regions, err := os.ReadFile("../artwork/testdata/regions.geojson")
	if err != nil {
		t.Fatal(err)
	}
	code, b, _ := e.raw(t, "PUT", "/regions?name_property=nope", regions)
	if code != 400 || !strings.Contains(string(b), "invalid_regions") {
		t.Fatalf("an unknown property = %d %s", code, b)
	}
	code, b, _ = e.raw(t, "PUT", "/regions", regions)
	var up server.RegionsUpload
	if code != 200 || json.Unmarshal(b, &up) != nil || up.NameProperty != "district" || len(up.Regions) != 9 {
		t.Fatalf("the regions: %d %s", code, b)
	}
	var st server.RegionsState
	_ = json.Unmarshal(e.mustAdmin(t, "GET", "/regions", nil, 200), &st)
	if len(st.Regions) != 9 || st.Version == "" || st.Regions[7].Name != "District 8" {
		t.Fatalf("the regions' state: %+v", st)
	}
	for _, u := range []string{st.Regions[7].URL, st.Regions[7].DarkURL} {
		code, b, h := e.raw(t, "GET", strings.TrimPrefix(u, server.AdminPath), nil)
		if code != 200 || h.Get("Content-Type") != "image/png" || !bytes.HasPrefix(b, []byte("\x89PNG")) {
			t.Errorf("%s = %d", u, code)
		}
	}
	if code, _, _ := e.raw(t, "GET", "/regions/District%2099/map/light", nil); code != 404 {
		t.Errorf("an unknown region's map = %d", code)
	}

	// Suggestions, from the names; none is set until the admin says.
	for id, name := range map[int]string{1101: "VF08 - Dispatch", 1102: "VF27 - Dispatch", 1103: "District 3 Ops"} {
		e.mustAdmin(t, "PUT", fmt.Sprintf("/systems/%d/talkgroups/%d", e.sys, id), map[string]any{"label": name[:4], "name": name, "tag": "dispatch"}, 201)
	}
	var sug []server.RegionSuggestion
	_ = json.Unmarshal(e.mustAdmin(t, "GET", "/regions/suggestions", nil, 200), &sug)
	var got []string
	for _, s := range sug {
		got = append(got, fmt.Sprintf("%d %s %s", s.TalkgroupID, s.Region, s.Why))
	}
	if want := []string{"1101 District 8 08", "1103 District 3 3"}; !slices.Equal(got, want) {
		t.Errorf("suggestions %q, want %q", got, want)
	}
	var tgv server.Talkgroup
	_ = json.Unmarshal(e.mustAdmin(t, "GET", fmt.Sprintf("/systems/%d/talkgroups/1101", e.sys), nil, 200), &tgv)
	if tgv.Region != nil {
		t.Fatal("a suggestion was set without the admin")
	}
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/1101", e.sys), map[string]any{"region": "District 8"}, 200)
	_ = json.Unmarshal(e.mustAdmin(t, "GET", "/regions/suggestions", nil, 200), &sug)
	if len(sug) != 1 || sug[0].TalkgroupID != 1103 {
		t.Errorf("after confirming one: %+v", sug)
	}

	// A new upload without District 8 leaves its talkgroup with none.
	var fc map[string]any
	_ = json.Unmarshal(regions, &fc)
	feats := fc["features"].([]any)
	fc["features"] = slices.Delete(feats, 7, 8)
	less, _ := json.Marshal(fc)
	code, b, _ = e.raw(t, "PUT", "/regions", less)
	if code != 200 || json.Unmarshal(b, &up) != nil || !slices.Equal(up.Removed, []string{"District 8"}) || up.TalkgroupsCleared != 1 {
		t.Fatalf("without District 8: %d %s", code, b)
	}
	_ = json.Unmarshal(e.mustAdmin(t, "GET", fmt.Sprintf("/systems/%d/talkgroups/1101", e.sys), nil, 200), &tgv)
	if tgv.Region != nil {
		t.Errorf("1101 still names %q", *tgv.Region)
	}
}

// TestIntegrationRegionSuggestionsByFamily: two agencies' region sets
// ("ABC District N" and "XYZ ..."); once each is set on some of its
// agency's talkgroups, its regions are suggested only for talkgroups in
// those groups, and an agency with no maps gets none (ADR 0065).
func TestIntegrationRegionSuggestionsByFamily(t *testing.T) {
	e := newEnv(t)
	e.recorder(t)
	regions, err := os.ReadFile("../artwork/testdata/regions.geojson")
	if err != nil {
		t.Fatal(err)
	}
	var fc map[string]any
	_ = json.Unmarshal(regions, &fc)
	names := []string{"ABC District 1", "ABC District 2", "ABC District 3", "ABC District 4", "ABC District 5",
		"ABC District 6", "XYZ Central", "XYZ Northern", "XYZ Southern"}
	for i, f := range fc["features"].([]any) {
		f.(map[string]any)["properties"].(map[string]any)["district"] = names[i]
	}
	regions, _ = json.Marshal(fc)
	if code, b, _ := e.raw(t, "PUT", "/regions", regions); code != 200 {
		t.Fatalf("regions: %d %s", code, b)
	}
	for _, tg := range []struct {
		id          int
		label, name string
		group       string
	}{
		{1201, "D01 Disp", "D01 Dispatch", "Alpha Brigades"},
		{1202, "Central", "Central Command", "Metro Fire Service"},
		{1203, "D05 Command", "D05 Command", "Alpha Brigades"},
		{1204, "ICC CMD 03", "ICC CMD 03 - Seaport", "Forest Crews"},
		{1205, "Bay 02", "Sandy Bay - Rock Point 02 (INCIDENT)", "Beach Rescue"},
		{1206, "XYZ North Ops", "XYZ Northern Ops", "Metro Fire Service"},
	} {
		e.mustAdmin(t, "PUT", fmt.Sprintf("/systems/%d/talkgroups/%d", e.sys, tg.id),
			map[string]any{"label": tg.label, "name": tg.name, "tag": "dispatch", "groups": []string{tg.group}}, 201)
	}
	suggested := func() []string {
		t.Helper()
		var sug []server.RegionSuggestion
		_ = json.Unmarshal(e.mustAdmin(t, "GET", "/regions/suggestions", nil, 200), &sug)
		var got []string
		for _, s := range sug {
			got = append(got, fmt.Sprintf("%d %s", s.TalkgroupID, s.Region))
		}
		return got
	}
	// Nothing set yet: every family is suggested for any talkgroup.
	if got, want := suggested(), []string{"1201 ABC District 1", "1203 ABC District 5", "1204 ABC District 3",
		"1205 ABC District 2", "1206 XYZ Northern"}; !slices.Equal(got, want) {
		t.Errorf("before any is set: %q, want %q", got, want)
	}
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/1201", e.sys), map[string]any{"region": "ABC District 1"}, 200)
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/1202", e.sys), map[string]any{"region": "XYZ Central"}, 200)
	if got, want := suggested(), []string{"1203 ABC District 5", "1206 XYZ Northern"}; !slices.Equal(got, want) {
		t.Errorf("by family: %q, want %q", got, want)
	}
}

// TestIntegrationArtworkSetupRoundTrip is A54: the setup's export carries
// the pictures, regions and credit, and an import of it into an empty
// deployment exports the same bytes.
func TestIntegrationArtworkSetupRoundTrip(t *testing.T) {
	e := newEnv(t)
	e.recorder(t)
	regions, _ := os.ReadFile("../artwork/testdata/regions.geojson")
	if code, b, _ := e.raw(t, "PUT", "/regions", regions); code != 200 {
		t.Fatalf("regions: %d %s", code, b)
	}
	e.mustAdmin(t, "PATCH", "/regions", map[string]any{"credit": "Map data: made up, CC BY 4.0"}, 200)
	e.mustAdmin(t, "PATCH", fmt.Sprintf("/systems/%d/talkgroups/1001", e.sys), map[string]any{"region": "District 5", "groups": []string{"North"}}, 200)
	e.uploadPicture(t, fmt.Sprintf("/systems/%d/talkgroups/1002/artwork", e.sys), testPicture(t, 70, color.NRGBA{9, 9, 9, 99}))
	e.uploadPicture(t, fmt.Sprintf("/groups/%d/artwork", e.groupID(t, "North")), testPicture(t, 90, color.NRGBA{90, 9, 9, 99}))

	code, first, _ := e.raw(t, "GET", "/setup", nil)
	if code != 200 {
		t.Fatalf("export: %d", code)
	}
	var s server.Setup
	if err := json.Unmarshal(first, &s); err != nil {
		t.Fatal(err)
	}
	if s.Artwork == nil || len(s.Artwork.Images) != 2 || len(s.Artwork.Regions) != 9 || s.Artwork.Credit == "" {
		t.Fatalf("the export's artwork: %+v", s.Artwork)
	}
	if strings.Count(string(first), "\n") > 400 {
		t.Errorf("the export is %d lines: a region's outline isn't on one", strings.Count(string(first), "\n"))
	}

	// Into an empty deployment.
	e2 := newEnv(t)
	var setup map[string]any
	_ = json.Unmarshal(first, &setup)
	body, _ := json.Marshal(map[string]any{"setup": setup, "dry_run": true})
	var rep server.ImportReport
	if code, b := e2.adminReq(t, "test admin", "POST", "/import", json.RawMessage(body)); code != 200 || json.Unmarshal(b, &rep) != nil {
		t.Fatalf("preview: %d %s", code, b)
	}
	var regionsRow *server.ImportResult
	for i := range rep.Results {
		if rep.Results[i].Kind == "regions" {
			regionsRow = &rep.Results[i]
		}
	}
	if regionsRow == nil || regionsRow.Result != server.ImportNew {
		t.Fatalf("the regions' row: %+v", regionsRow)
	}
	body, _ = json.Marshal(map[string]any{"setup": setup, "plan": rep.Plan})
	if code, b := e2.adminReq(t, "test admin", "POST", "/import", json.RawMessage(body)); code != 200 {
		t.Fatalf("import: %d %s", code, b)
	}
	_, second, _ := e2.raw(t, "GET", "/setup", nil)
	var s2 server.Setup
	_ = json.Unmarshal(second, &s2)
	a1, _ := json.Marshal(s.Artwork)
	a2, _ := json.Marshal(s2.Artwork)
	if !bytes.Equal(a1, a2) {
		t.Error("the artwork exported again isn't the same")
	}
	if tg := findSetupTalkgroup(s2, 1001); tg == nil || tg.Region == nil || *tg.Region != "District 5" {
		t.Errorf("1001 after the import: %+v", tg)
	}
	if tg := findSetupTalkgroup(s2, 1002); tg == nil || tg.Artwork == nil {
		t.Errorf("1002 after the import: %+v", tg)
	}

	// A row naming a region or picture that isn't anywhere is refused.
	bad := `{"format":"radioarchive-setup","version":1,"systems":[{"id":` + fmt.Sprint(e.sys) +
		`,"talkgroups":[{"id":1001,"region":"Atlantis"}]}]}`
	body = []byte(`{"dry_run":true,"setup":` + bad + `}`)
	if code, b := e2.adminReq(t, "test admin", "POST", "/import", json.RawMessage(body)); code != 400 || !strings.Contains(string(b), "unknown_region") {
		t.Errorf("an unknown region: %d %s", code, b)
	}
}

func findSetupTalkgroup(s server.Setup, id int32) *server.SetupTalkgroup {
	for _, x := range s.Systems {
		for i := range x.Talkgroups {
			if x.Talkgroups[i].ID == id {
				return &x.Talkgroups[i]
			}
		}
	}
	return nil
}
