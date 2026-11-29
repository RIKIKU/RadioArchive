package artwork

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

var names9 = []string{"District 1", "District 2", "District 3", "District 4", "District 5", "District 6",
	"District 7", "District 8", "District 9"}

func TestPatchOf(t *testing.T) {
	for _, c := range []struct {
		why     string
		regions []string
		want    []string // nil: no patch map
		alt     string
	}{
		{"one region", []string{"District 8"}, nil, ""},
		{"one region twice", []string{"District 8", "District 8"}, nil, ""},
		{"none", []string{"", ""}, nil, ""},
		{"one region and a talkgroup with none", []string{"District 8", ""}, nil, ""},
		{"two", []string{"District 8", "District 3"}, []string{"District 3", "District 8"}, "Map of District 3 and District 8"},
		{"two and one with none", []string{"", "District 8", "District 3"}, []string{"District 3", "District 8"}, "Map of District 3 and District 8"},
		{"three", []string{"District 9", "District 2", "District 5", "District 2"}, []string{"District 2", "District 5", "District 9"},
			"Map of District 2, District 5 and District 9"},
		{"a region the version doesn't have", []string{"District 8", "District 99"}, nil, ""},
	} {
		p, ok := PatchOf(c.regions, names9, "v1", "Map data: example")
		if ok != (c.want != nil) {
			t.Errorf("%s: %v", c.why, ok)
			continue
		}
		if !ok {
			continue
		}
		if p.Kind != Patch || !slices.Equal(p.Regions, c.want) || p.Alt != c.alt || p.Credit != "Map data: example" || !p.Themed() {
			t.Errorf("%s: %+v", c.why, p)
		}
	}
	if _, ok := PatchOf([]string{"District 3", "District 8"}, names9, "", ""); ok {
		t.Error("a patch map with no regions kept")
	}
	many := slices.Clone(names9)
	for i := range 3 {
		many = append(many, "Extra "+string(rune('A'+i)))
	}
	if _, ok := PatchOf(many, many, "v1", ""); ok {
		t.Errorf("a map of %d regions, over %d", len(many), MaxPatchRegions)
	}
	if _, ok := PatchOf(many[:MaxPatchRegions], many, "v1", ""); !ok {
		t.Errorf("no map of %d regions", MaxPatchRegions)
	}
}

func TestPatchKeys(t *testing.T) {
	p, _ := PatchOf([]string{"District 8", "District 3", "District 5"}, names9, "v1", "")
	// Deterministic: the same regions, in any order, from the names in any
	// order, are the same key.
	shuffled := slices.Clone(names9)
	slices.Reverse(shuffled)
	q, _ := PatchOf([]string{"District 5", "District 8", "District 3"}, shuffled, "v1", "")
	if p.Key(Light) != q.Key(Light) || p.Key(Dark) != q.Key(Dark) {
		t.Error("the same patch has two keys")
	}
	keys := map[string]string{"light": p.Key(Light), "dark": p.Key(Dark)}
	other, _ := PatchOf([]string{"District 3", "District 8"}, names9, "v1", "")
	keys["fewer"] = other.Key(Light)
	moved, _ := PatchOf([]string{"District 8", "District 3", "District 5"}, names9, "v2", "")
	keys["new version"] = moved.Key(Light)
	single := Picture{Kind: MapOf, Region: "District 8", RegionVersion: "v1"}
	keys["one region"] = single.Key(Light)
	seen := map[string]bool{}
	for why, k := range keys {
		if len(k) != 32 || strings.Trim(k, "0123456789abcdef") != "" {
			t.Errorf("%s: key %q isn't 32 lower-case hex digits", why, k)
		}
		if seen[k] {
			t.Errorf("%s: key %q is another's", why, k)
		}
		seen[k] = true
	}

	// The key reads back to its regions and theme, under its version only.
	for _, th := range []Theme{Light, Dark} {
		rs, got, ok := PatchFromKey(p.Key(th), shuffled, "v1")
		if !ok || got != th || !slices.Equal(rs, p.Regions) {
			t.Errorf("%s: read back %q %s %v", th, rs, got, ok)
		}
	}
	if _, _, ok := PatchFromKey(p.Key(Light), names9, "v2"); ok {
		t.Error("a key read under another version")
	}
	if _, _, ok := PatchFromKey(single.Key(Light), names9, "v1"); ok {
		t.Error("a region map's key read as a patch's")
	}
	for _, k := range []string{strings.Repeat("0", 32), strings.Repeat("f", 32), "abc", strings.Repeat("g", 32)} {
		if _, _, ok := PatchFromKey(k, names9, "v1"); ok {
			t.Errorf("made-up key %q read", k)
		}
	}
}

func TestMapDrawsAPatch(t *testing.T) {
	m := NewMap(fixture(t).Regions)
	is := []int{m.byName["District 1"], m.byName["District 5"], m.byName["District 9"]}
	var nb []int
	for _, i := range is {
		for _, j := range m.neighbours(i) {
			if !slices.Contains(is, j) && !slices.Contains(nb, j) {
				nb = append(nb, j)
			}
		}
	}
	f := m.frameOf(is, nb)
	for _, i := range is {
		b := m.regions[i].b
		if !f.has(pt{b.x0, b.y0}) || !f.has(pt{b.x1, b.y1}) {
			t.Errorf("the frame %v leaves out %s's %v", f, m.regions[i].name, b)
		}
	}
	for _, th := range []Theme{Light, Dark} {
		img, err := m.DrawAll([]string{"District 9", "District 1", "District 5"}, th, DrawnSide)
		if err != nil {
			t.Fatal(err)
		}
		// Each region is filled: some of the accent inside each one's box.
		scale := float64(DrawnSide) / f.w()
		for _, i := range is {
			b := m.regions[i].b
			found := false
			for y := int((b.y0 - f.y0) * scale); y < int((b.y1-f.y0)*scale) && !found; y += 4 {
				for x := int((b.x0 - f.x0) * scale); x < int((b.x1-f.x0)*scale) && !found; x += 4 {
					found = near(img.At(x, y), token("--accent", th))
				}
			}
			if !found {
				t.Errorf("%s: %s isn't filled", th, m.regions[i].name)
			}
		}
	}
	// One region's map is drawn as it was.
	a, _ := m.Draw("District 5", Light, DrawnSide)
	b, _ := m.DrawAll([]string{"District 5", "District 5"}, Light, DrawnSide)
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Error("one region drawn with DrawAll differs from Draw")
	}
	if _, err := m.DrawAll([]string{"District 5", "District 99"}, Light, DrawnSide); !errors.Is(err, ErrNoRegion) {
		t.Errorf("an unknown region: %v", err)
	}
}

func TestRendererDrawsAPatch(t *testing.T) {
	src := &fakeSource{regions: fixture(t).Regions}
	r := NewRenderer(src)
	p, ok := PatchOf([]string{"District 2", "District 3"}, names9, Version(src.regions), "")
	if !ok {
		t.Fatal("no patch map")
	}
	ct, b, err := r.Bytes(context.Background(), p, Dark)
	if err != nil || ct != PNG || !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Fatalf("a patch map: %s %v", ct, err)
	}
	stale := p
	stale.RegionVersion = "old"
	if _, _, err := r.Bytes(context.Background(), stale, Light); !errors.Is(err, ErrNoRegion) {
		t.Errorf("an old version: %v", err)
	}
}
