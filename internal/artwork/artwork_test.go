package artwork

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/led"
)

func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func decode(t *testing.T, b []byte) image.Image {
	t.Helper()
	m, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func near(a, b color.Color) bool {
	r1, g1, b1, a1 := a.RGBA()
	r2, g2, b2, a2 := b.RGBA()
	d := func(x, y uint32) bool { return x-y < 0x0900 || y-x < 0x0900 }
	return d(r1, r2) && d(g1, g2) && d(b1, b2) && d(a1, a2)
}

func TestNormalizePadsToASquarePNG(t *testing.T) {
	red := color.NRGBA{200, 10, 10, 255}
	im, err := Normalize(pngOf(t, 300, 150, red))
	if err != nil {
		t.Fatal(err)
	}
	if im.ContentType != PNG || im.Size != 300 || im.Format != "png" || im.SourceWidth != 300 || im.SourceHeight != 150 {
		t.Fatalf("got %s %d %s %dx%d", im.ContentType, im.Size, im.Format, im.SourceWidth, im.SourceHeight)
	}
	if err := CheckKept(im.ID, im.ContentType, im.Size, im.Data); err != nil {
		t.Fatalf("Normalize's output isn't what CheckKept takes: %v", err)
	}
	m := decode(t, im.Data)
	if b := m.Bounds(); b.Dx() != 300 || b.Dy() != 300 {
		t.Fatalf("bounds %v", b)
	}
	if _, _, _, a := m.At(150, 5).RGBA(); a != 0 {
		t.Errorf("the padding above isn't clear: alpha %d", a)
	}
	if !near(m.At(150, 150), red) {
		t.Errorf("the middle is %v, want %v", m.At(150, 150), red)
	}
	notes := strings.Join(im.Notes(), " ")
	if !strings.Contains(notes, "smaller than the 512 × 512 px") || !strings.Contains(notes, "isn't square") {
		t.Errorf("notes %q", notes)
	}
}

func TestNormalizeSquarePhotoIsAJPEG(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 2000, 2000))
	for y := range 2000 {
		for x := range 2000 {
			m.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, nil); err != nil {
		t.Fatal(err)
	}
	im, err := Normalize(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if im.ContentType != JPEG || im.Size != MaxSide || len(im.Notes()) != 0 {
		t.Fatalf("got %s %d %q", im.ContentType, im.Size, im.Notes())
	}
	if !bytes.HasPrefix(im.Data, []byte{0xff, 0xd8}) {
		t.Fatal("not a JPEG")
	}
}

func TestNormalizeSmallIsEnlarged(t *testing.T) {
	im, err := Normalize(pngOf(t, 10, 10, color.Black))
	if err != nil {
		t.Fatal(err)
	}
	if im.Size != MinSide {
		t.Fatalf("size %d, want %d", im.Size, MinSide)
	}
}

func TestNormalizeSVGIsDrawnToPixels(t *testing.T) {
	svg, err := os.ReadFile("testdata/logo.svg")
	if err != nil {
		t.Fatal(err)
	}
	if Sniff(svg) != "svg" {
		t.Fatal("logo.svg isn't sniffed as an SVG")
	}
	im, err := Normalize(svg)
	if err != nil {
		t.Fatal(err)
	}
	if im.ContentType != PNG || im.Size != MaxSide || im.Format != "svg" {
		t.Fatalf("got %s %d %s", im.ContentType, im.Size, im.Format)
	}
	if bytes.Contains(im.Data, []byte("script")) || bytes.Contains(im.Data, []byte("example.com")) {
		t.Fatal("the SVG's script or link is in the picture's bytes")
	}
	m := decode(t, im.Data)
	// The shield's blue, at its top, inside the star's points.
	if !near(m.At(512, 200), color.NRGBA{0x2e, 0x4a, 0x7d, 255}) {
		t.Errorf("the shield is %v", m.At(512, 200))
	}
	if _, _, _, a := m.At(5, 5).RGBA(); a != 0 {
		t.Errorf("the corner isn't clear")
	}
}

func TestNormalizeRefuses(t *testing.T) {
	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	for _, c := range []struct {
		why  string
		b    []byte
		want error
	}{
		{"a GIF", gif, ErrUnsupported},
		{"text", []byte("hello"), ErrUnsupported},
		{"an HTML page", []byte("<html><svg></svg></html>"), ErrUnsupported},
		{"a PNG that's too wide", pngOf(t, MaxSourceSide+1, 1, color.Black), ErrTooBig},
		{"a broken PNG", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...), ErrUnreadable},
		{"an SVG with no size", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`), ErrUnreadable},
		{"a file over 8 MB", make([]byte, MaxUploadBytes+1), ErrTooBig},
	} {
		if _, err := Normalize(c.b); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.why, err, c.want)
		}
	}
}

func TestCheckKeptRefuses(t *testing.T) {
	im, err := Normalize(pngOf(t, 100, 100, color.NRGBA{255, 255, 255, 128}))
	if err != nil {
		t.Fatal(err)
	}
	if im.ContentType != PNG {
		t.Fatalf("a translucent picture is kept as %s", im.ContentType)
	}
	if err := CheckKept(strings.Repeat("0", 64), im.ContentType, im.Size, im.Data); err == nil {
		t.Error("a wrong id was taken")
	}
	if err := CheckKept(im.ID, JPEG, im.Size, im.Data); err == nil {
		t.Error("a PNG said to be a JPEG was taken")
	}
	if err := CheckKept(im.ID, im.ContentType, im.Size+1, im.Data); err == nil {
		t.Error("a wrong size was taken")
	}
	odd := pngOf(t, 100, 50, color.White)
	if err := CheckKept(idOf(odd), PNG, 100, odd); err == nil {
		t.Error("an image that isn't square was taken")
	}
}

func fixture(t *testing.T) RegionFile {
	t.Helper()
	f, err := os.Open("testdata/regions.geojson")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rf, err := ReadRegions(f, "")
	if err != nil {
		t.Fatal(err)
	}
	return rf
}

func TestReadRegionsFixture(t *testing.T) {
	rf := fixture(t)
	if rf.NameProperty != "district" || !slices.Equal(rf.Properties, []string{"district", "number", "region_code"}) {
		t.Fatalf("named by %q of %q", rf.NameProperty, rf.Properties)
	}
	if len(rf.Regions) != 9 || rf.Regions[0].Name != "District 1" || rf.Skipped != 0 {
		t.Fatalf("%d regions, first %q, %d skipped", len(rf.Regions), rf.Regions[0].Name, rf.Skipped)
	}
	var d8 Region
	for _, r := range rf.Regions {
		if r.Name == "District 8" {
			d8 = r
		}
	}
	if len(d8.Polygons) != 2 {
		t.Fatalf("District 8 has %d polygons, want its land and its island", len(d8.Polygons))
	}
	// Kept as read: the geometry reads back the same, and the version with it.
	for _, r := range rf.Regions {
		back, err := RegionOf(r.Name, r.GeometryJSON())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(back.GeometryJSON(), r.GeometryJSON()) {
			t.Fatalf("%s's geometry doesn't read back the same", r.Name)
		}
	}
	if v := Version(rf.Regions); len(v) != 32 || v != Version(slices.Clone(rf.Regions)) {
		t.Fatalf("version %q", v)
	}
	// By another property.
	f, _ := os.Open("testdata/regions.geojson")
	defer f.Close()
	by, err := ReadRegions(f, "region_code")
	if err != nil || by.Regions[0].Name != "EX01" {
		t.Fatalf("by region_code: %v %v", err, by.Regions)
	}
}

func TestReadRegionsRefuses(t *testing.T) {
	for _, c := range []struct{ why, body, prop string }{
		{"not JSON", "nope", ""},
		{"a Feature", `{"type":"Feature","geometry":null}`, ""},
		{"no features", `{"type":"FeatureCollection"}`, ""},
		{"projected", `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"name":"A"},"geometry":{"type":"Polygon","coordinates":[[[2500000,2400000],[2500100,2400000],[2500100,2400100],[2500000,2400000]]]}}]}`, ""},
		{"no such property", `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"name":"A"},"geometry":{"type":"Polygon","coordinates":[[[1,1],[2,1],[2,2],[1,1]]]}}]}`, "zone"},
		{"no polygons", `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"name":"A"},"geometry":{"type":"Point","coordinates":[1,1]}}]}`, ""},
	} {
		if _, err := ReadRegions(strings.NewReader(c.body), c.prop); !errors.Is(err, ErrRegions) {
			t.Errorf("%s: %v", c.why, err)
		}
	}
	if _, err := RegionOf(" A", []byte(`[[[[1,1],[2,1],[2,2],[1,1]]]]`)); err == nil {
		t.Error("a name with a leading space was taken")
	}
	if _, err := RegionOf("A", []byte(`[[[[1,1],[2,1]]]]`)); err == nil {
		t.Error("a ring of 2 points was taken")
	}
}

func TestMapDrawsTheRegionWithContext(t *testing.T) {
	m := NewMap(fixture(t).Regions)
	if len(m.edge) == 0 {
		t.Fatal("the land has no edge")
	}
	i := m.byName["District 5"]
	nb := m.neighbours(i)
	var names []string
	for _, j := range nb {
		names = append(names, m.regions[j].name)
	}
	slices.Sort(names)
	for _, want := range []string{"District 2", "District 4", "District 6", "District 8"} {
		if !slices.Contains(names, want) {
			t.Errorf("District 5's neighbours %q lack %s", names, want)
		}
	}
	if slices.Contains(names, "District 5") {
		t.Error("District 5 is its own neighbour")
	}
	// The frame shows the land's edge or half a neighbour (ADR 0061).
	f := m.frame(i, nb)
	edge := slices.ContainsFunc(m.edge, f.has)
	half := slices.ContainsFunc(nb, func(j int) bool { b := m.regions[j].b; return b.and(f).area() >= b.area()/2 })
	if !edge && !half {
		t.Error("District 5's frame shows neither the land's edge nor half a neighbour")
	}
	if f.w() < m.regions[i].b.w()*2 {
		t.Errorf("District 5's frame (%v wide) doesn't give it room: it's %v", f.w(), m.regions[i].b.w())
	}
	for _, th := range []Theme{Light, Dark} {
		img, err := m.Draw("District 5", th, DrawnSide)
		if err != nil {
			t.Fatal(err)
		}
		if got := img.At(DrawnSide/2, DrawnSide/2); !near(got, token("--accent", th)) {
			t.Errorf("%s: the middle is %v, not the accent", th, got)
		}
		if got := img.At(2, 2); !near(got, token("--surface", th)) && !near(got, token("--bg", th)) {
			t.Errorf("%s: the corner is %v", th, got)
		}
	}
	// A coastal region shows the sea, in the page's colour.
	img, err := m.Draw("District 8", Light, DrawnSide)
	if err != nil {
		t.Fatal(err)
	}
	sea := 0
	for y := DrawnSide - 20; y < DrawnSide; y++ {
		for x := 0; x < DrawnSide; x++ {
			if near(img.At(x, y), token("--bg", Light)) {
				sea++
			}
		}
	}
	if sea == 0 {
		t.Error("District 8's map shows no sea along its bottom")
	}
	if _, err := m.Draw("District 99", Light, DrawnSide); !errors.Is(err, ErrNoRegion) {
		t.Errorf("an unknown region: %v", err)
	}
}

// TestSamples writes every region's map and a tile, both themes, to
// $ARTWORK_SAMPLES, to look at by eye; without it, it's skipped.
// ARTWORK_GEOJSON reads another file of regions instead of the fixture.
func TestSamples(t *testing.T) {
	dir := os.Getenv("ARTWORK_SAMPLES")
	if dir == "" {
		t.Skip("ARTWORK_SAMPLES isn't set")
	}
	regions := fixture(t).Regions
	if p := os.Getenv("ARTWORK_GEOJSON"); p != "" {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		rf, err := ReadRegions(f, os.Getenv("ARTWORK_NAME_PROPERTY"))
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		regions = rf.Regions
	}
	m := NewMap(regions)
	for _, r := range regions {
		for _, th := range []Theme{Light, Dark} {
			img, err := m.Draw(r.Name, th, DrawnSide)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := encodePNG(img)
			if err := os.WriteFile(dir+"/"+strings.ReplaceAll(r.Name, "/", "-")+"-"+th.String()+".png", b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// ARTWORK_PATCHES draws patches' maps too (ADR 0063): sets of region
	// names, the names split by commas, the sets by semicolons.
	for i, set := range strings.Split(os.Getenv("ARTWORK_PATCHES"), ";") {
		if set == "" {
			continue
		}
		for _, th := range []Theme{Light, Dark} {
			img, err := m.DrawAll(strings.Split(set, ","), th, DrawnSide)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := encodePNG(img)
			if err := os.WriteFile(fmt.Sprintf("%s/patch-%d-%s.png", dir, i+1, th), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, th := range []Theme{Light, Dark} {
		img, _ := DrawInitials("EFS", "red", th, DrawnSide)
		b, _ := encodePNG(img)
		_ = os.WriteFile(dir+"/tile-"+th.String()+".png", b, 0o644)
	}
}

func TestInitials(t *testing.T) {
	for in, want := range map[string]string{
		"North":                  "NO",
		"EFS":                    "EFS",
		"abc":                    "ABC",
		"Example Fire Service":   "EFS",
		"Country Fire Example 2": "CFE",
		"Fire & Rescue":          "FR",
		"":                       "?",
		"Ēxample":                "ĒX",
	} {
		if got := Initials(in); got != want {
			t.Errorf("Initials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDrawInitials(t *testing.T) {
	for _, th := range []Theme{Light, Dark} {
		// A preset, and a dark navy that Harbour's dark theme lightens
		// (package led): the tile is the colour as the page draws it.
		for _, colour := range []string{"red", "#1b2a4a"} {
			img, err := DrawInitials("EFS", colour, th, DrawnSide)
			if err != nil {
				t.Fatal(err)
			}
			c, _ := led.Colour(colour, led.Harbour, th == Dark)
			want := color.NRGBA{c.R, c.G, c.B, 0xff}
			if !near(img.At(3, 3), want) {
				t.Errorf("%s %s: the tile is %v, want %v", th, colour, img.At(3, 3), want)
			}
			ink := 0
			for y := 0; y < DrawnSide; y += 4 {
				for x := 0; x < DrawnSide; x += 4 {
					if !near(img.At(x, y), want) {
						ink++
					}
				}
			}
			if ink < 200 {
				t.Errorf("%s %s: the initials hardly show (%d)", th, colour, ink)
			}
		}
	}
	img, _ := DrawInitials("NO", "", Light, 64)
	if !near(img.At(1, 1), token("--accent-soft", Light)) {
		t.Errorf("no LED colour: %v", img.At(1, 1))
	}
}

func ptr(s string) *string { return &s }

func TestChoose(t *testing.T) {
	logo, other := ptr("aa"), ptr("bb")
	groups := []Group{{Name: "North", LEDColour: "blue"}, {Name: "Example Fire Service", Artwork: logo}, {Name: "Other", Artwork: other}}
	for _, c := range []struct {
		why  string
		in   Choice
		want Picture
	}{
		{"its own", Choice{Artwork: ptr("cc"), Region: ptr("District 8"), RegionVersion: "v", Groups: groups},
			Picture{Kind: Own, Image: "cc"}},
		{"its region", Choice{Region: ptr("District 8"), RegionVersion: "v", Credit: "CC BY", Groups: groups},
			Picture{Kind: MapOf, Region: "District 8", RegionVersion: "v", Alt: "Map of District 8", Credit: "CC BY"}},
		{"a region with no regions kept", Choice{Region: ptr("District 8"), Groups: groups},
			Picture{Kind: Logo, Image: "aa", Alt: "Example Fire Service logo"}},
		{"its first group with a logo", Choice{Groups: groups}, Picture{Kind: Logo, Image: "aa", Alt: "Example Fire Service logo"}},
		{"its first group's initials", Choice{Groups: groups[:1]}, Picture{Kind: Tile, Initials: "NO", LEDColour: "blue"}},
		{"no group", Choice{Name: "Dispatch North", LEDColour: "green"}, Picture{Kind: Tile, Initials: "DN", LEDColour: "green"}},
	} {
		if got := Choose(c.in); !got.Equal(c.want) {
			t.Errorf("%s: %+v, want %+v", c.why, got, c.want)
		}
	}
}

func TestKeys(t *testing.T) {
	own := Picture{Kind: Own, Image: "aa"}
	if own.Key(Light) != own.Key(Dark) || own.Themed() {
		t.Error("an upload's key differs by theme")
	}
	mp := Picture{Kind: MapOf, Region: "District 8", RegionVersion: "v1"}
	if mp.Key(Light) == mp.Key(Dark) || !mp.Themed() {
		t.Error("a map's key is the same in both themes")
	}
	moved := mp
	moved.RegionVersion = "v2"
	if moved.Key(Light) == mp.Key(Light) {
		t.Error("new outlines kept the old key")
	}
	if k := own.Key(Light); len(k) != 32 || strings.Contains(k, "aa") {
		t.Errorf("key %q", k)
	}
}

func TestSuggest(t *testing.T) {
	districts := []string{"District 1", "District 8", "District 18", "District 27"}
	got := Suggest(districts, []Named{
		{1, 101, "VF08", "VF08 - Dispatch", nil, ""},
		{1, 102, "VF27", "District 27 Dispatch", nil, ""},
		{1, 103, "FG 41", "Fireground 41", nil, ""},
		{1, 104, "OPS 1 8", "Ops 1 and 8", nil, ""},
		{1, 105, "VF018", "Dispatch", nil, ""},
	})
	want := []Suggestion{{1, 101, "District 8", "08"}, {1, 102, "District 27", "27"}, {1, 105, "District 18", "018"}}
	if !slices.Equal(got, want) {
		t.Errorf("districts: %+v, want %+v", got, want)
	}
	places := []string{"North", "South", "North East", "Harbour City"}
	got = Suggest(places, []Named{
		{1, 1, "DISP N", "Dispatch North", nil, ""},
		{1, 2, "NE", "North East Ops", nil, ""},
		{1, 3, "HC", "Harbour City Fire", nil, ""},
		{1, 4, "W", "West", nil, ""},
	})
	want = []Suggestion{{1, 1, "North", "North"}, {1, 2, "North East", "North East"}, {1, 3, "Harbour City", "Harbour City"}}
	if !slices.Equal(got, want) {
		t.Errorf("places: %+v, want %+v", got, want)
	}
}

func TestFamily(t *testing.T) {
	for in, want := range map[string]string{
		"ABC District 8":  "abc",
		"abc district 9":  "abc",
		"XYZ Central":     "xyz",
		"XYZ: Northern":   "xyz",
		"North":           "north",
		"  North  East  ": "north",
		"District 18":     "district",
		"":                "",
	} {
		if got := Family(in); got != want {
			t.Errorf("Family(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSuggestByFamily: a family's regions are suggested only for
// talkgroups in the groups of those already in one of them.
func TestSuggestByFamily(t *testing.T) {
	regions := []string{"ABC District 2", "ABC District 5", "ABC District 8", "ABC District 22",
		"XYZ Central", "XYZ Northern", "XYZ Southern"}
	got := Suggest(regions, []Named{
		{1, 1, "D08 Disp", "D08 Dispatch", []string{"Alpha Brigades"}, "ABC District 8"},
		{1, 2, "Central", "Central Command", []string{"Metro Fire Service"}, "XYZ Central"},
		{1, 10, "D05 Command", "D05 Command", []string{"Alpha Brigades"}, ""},
		{1, 11, "ICC CMD 22", "ICC CMD 22 - Seaport", []string{"Forest Crews"}, ""},
		{1, 12, "Bay 02", "Sandy Bay - Rock Point 02 (INCIDENT)", []string{"Beach Rescue"}, ""},
		{1, 13, "XYZ Northern Ops", "XYZ Northern Ops", []string{"Metro Fire Service"}, ""},
		{1, 14, "XYZ Northern Ops", "XYZ Northern Ops", []string{"Alpha Brigades"}, ""},
		{1, 15, "D22", "D22 Ops", nil, ""},
		{1, 16, "XYZ Southern", "XYZ Southern Ops", []string{"Forest Crews", "Metro Fire Service"}, ""},
	})
	want := []Suggestion{{1, 10, "ABC District 5", "05"}, {1, 13, "XYZ Northern", "XYZ Northern"},
		{1, 16, "XYZ Southern", "XYZ Southern"}}
	if !slices.Equal(got, want) {
		t.Errorf("by family: %+v, want %+v", got, want)
	}

	// Until a family's regions are named by some talkgroup, they are
	// suggested for any.
	got = Suggest(regions, []Named{
		{1, 11, "ICC CMD 22", "ICC CMD 22 - Seaport", []string{"Forest Crews"}, ""},
		{1, 15, "D22", "D22 Ops", nil, ""},
	})
	want = []Suggestion{{1, 11, "ABC District 22", "22"}, {1, 15, "ABC District 22", "22"}}
	if !slices.Equal(got, want) {
		t.Errorf("nothing set: %+v, want %+v", got, want)
	}
	// One named by a talkgroup in no group: for talkgroups in no group.
	got = Suggest(regions, []Named{
		{1, 1, "D08", "D08 Dispatch", nil, "ABC District 8"},
		{1, 11, "ICC CMD 22", "ICC CMD 22 - Seaport", []string{"Forest Crews"}, ""},
		{1, 15, "D22", "D22 Ops", nil, ""},
	})
	want = []Suggestion{{1, 15, "ABC District 22", "22"}}
	if !slices.Equal(got, want) {
		t.Errorf("set in no group: %+v, want %+v", got, want)
	}
}

type fakeSource struct {
	regions []Region
	reads   int
}

func (f *fakeSource) Image(context.Context, string) (string, []byte, error) {
	return PNG, []byte("stored"), nil
}

func (f *fakeSource) Regions(context.Context) (string, []Region, error) {
	f.reads++
	return Version(f.regions), f.regions, nil
}

func TestRenderer(t *testing.T) {
	src := &fakeSource{regions: fixture(t).Regions}
	r := NewRenderer(src)
	ctx := context.Background()
	ct, b, err := r.Bytes(ctx, Picture{Kind: Logo, Image: "x"}, Dark)
	if err != nil || ct != PNG || string(b) != "stored" {
		t.Fatalf("an upload: %s %q %v", ct, b, err)
	}
	p := Picture{Kind: MapOf, Region: "District 3", RegionVersion: Version(src.regions)}
	_, b1, err := r.Bytes(ctx, p, Light)
	if err != nil || !bytes.HasPrefix(b1, []byte("\x89PNG")) {
		t.Fatalf("a map: %v", err)
	}
	_, b2, _ := r.Bytes(ctx, p, Light)
	_, b3, _ := r.Bytes(ctx, p, Dark)
	if !bytes.Equal(b1, b2) || bytes.Equal(b1, b3) || src.reads != 1 {
		t.Errorf("same %v, themes differ %v, regions read %d times", bytes.Equal(b1, b2), !bytes.Equal(b1, b3), src.reads)
	}
	stale := p
	stale.RegionVersion = "old"
	if _, _, err := r.Bytes(ctx, stale, Light); !errors.Is(err, ErrNoRegion) {
		t.Errorf("an old version: %v", err)
	}
	if _, b, err := r.Bytes(ctx, Picture{Kind: Tile, Initials: "NO"}, Light); err != nil || !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Errorf("a tile: %v", err)
	}
}
