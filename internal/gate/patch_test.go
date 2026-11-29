package gate

import (
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/artwork"
	"github.com/RIKIKU/RadioArchive/internal/store/db"
)

// A patched call's own picture (ADR 0063).
func TestPatchArtwork(t *testing.T) {
	logo := `[{"name":"Example Fire Service","sort_order":0,"alert":null,"led_colour":null,"artwork":"` +
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" + `"}]`
	// Public talkgroups only, as the public_talkgroups view gives them:
	// 1009, hidden, names District 9 but isn't here.
	rows := []db.GateCatalogueRow{
		{SystemID: 1, TalkgroupID: 1001, Name: "Dispatch North", Region: s("District 8"), Groups: []byte(`[]`)},
		{SystemID: 1, TalkgroupID: 1002, Name: "Dispatch East", Region: s("District 3"), Groups: []byte(`[]`)},
		{SystemID: 1, TalkgroupID: 1003, Name: "Dispatch West", Region: s("District 5"), Groups: []byte(`[]`)},
		{SystemID: 1, TalkgroupID: 1004, Name: "Fireground 41", Groups: []byte(logo)},
		{SystemID: 1, TalkgroupID: 1005, Name: "Dispatch North 2", Region: s("District 8"), Groups: []byte(`[]`)},
		{SystemID: 2, TalkgroupID: 1002, Name: "Other network's", Region: s("District 4"), Groups: []byte(`[]`)},
	}
	names := []string{"District 1", "District 2", "District 3", "District 4", "District 5", "District 6",
		"District 7", "District 8", "District 9"}
	build := func() *Catalogue {
		c, err := catalogueOf(1, rows, "v1", "Map data: example", names)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := build()
	for _, x := range []struct {
		why     string
		tg      int32
		patched []int32
		alt     string // "": the talkgroup's own picture
	}{
		{"no patch", 1001, nil, ""},
		{"two regions", 1001, []int32{1002}, "Map of District 3 and District 8"},
		{"three regions", 1003, []int32{1002, 1001}, "Map of District 3, District 5 and District 8"},
		{"a talkgroup with no region doesn't count", 1001, []int32{1004}, ""},
		{"nor stop the others", 1004, []int32{1001, 1002}, "Map of District 3 and District 8"},
		{"the same region twice", 1001, []int32{1005}, ""},
		{"a hidden talkgroup's region never shows", 1001, []int32{1009}, ""},
		{"an ID the system doesn't list", 1001, []int32{4242}, ""},
	} {
		a := c.patchArtwork(1, x.tg, x.patched)
		if (a == nil) != (x.alt == "") || (a != nil && (a.Alt != x.alt || a.Credit != "Map data: example")) {
			t.Errorf("%s: %+v, want %q", x.why, a, x.alt)
		}
	}
	// Another system's talkgroup of the same ID is never its patch's.
	if a := c.patchArtwork(2, 1002, []int32{1001}); a != nil {
		t.Errorf("another system's 1001 counted: %+v", a)
	}

	// The keys: deterministic, served by the catalogue, and by one built
	// again (a restart) with nothing remembered.
	a := c.patchArtwork(1, 1001, []int32{1002, 1003})
	if b := c.patchArtwork(1, 1002, []int32{1003, 1001}); *b != *a {
		t.Errorf("the same regions, another key: %+v, %+v", a, b)
	}
	if a.Light == a.Dark || a.Light == c.Talkgroups[0].ArtworkKey(artwork.Light) {
		t.Errorf("keys %+v", a)
	}
	for _, cat := range []*Catalogue{c, build()} {
		for key, th := range map[string]artwork.Theme{a.Light: artwork.Light, a.Dark: artwork.Dark} {
			x, ok := cat.patchByKey(key)
			if !ok || x.t != th || x.p.Kind != artwork.Patch || len(x.p.Regions) != 3 || x.p.Key(th) != key {
				t.Errorf("%s key not served: %+v %v", th, x, ok)
			}
		}
	}
	// A key of a region only a hidden talkgroup names isn't served, nor
	// one of another version, nor a talkgroup's own key.
	hidden, _ := artwork.PatchOf([]string{"District 8", "District 9"}, names, "v1", "")
	moved, _ := artwork.PatchOf([]string{"District 8", "District 3"}, names, "v0", "")
	for why, key := range map[string]string{"hidden": hidden.Key(artwork.Light), "old version": moved.Key(artwork.Light),
		"a talkgroup's": c.Talkgroups[0].ArtworkKey(artwork.Light)} {
		if _, ok := c.patchByKey(key); ok {
			t.Errorf("%s key served as a patch map", why)
		}
	}
}
