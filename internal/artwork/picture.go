package artwork

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
)

// Which picture a call gets (R119; ADR 0061): the talkgroup's own, else
// its region's map, else the first of its groups (in their order) that
// has one, else a tile of its first group's initials on that group's LED
// colour (the talkgroup's name's, and its own LED colour, when it has no
// group). Never blank.

// Kind is where a picture comes from.
type Kind string

// The kinds, in the order the rule tries them.
const (
	Own   Kind = "talkgroup"
	MapOf Kind = "region"
	Logo  Kind = "group"
	Tile  Kind = "initials"
	// Patch is a patched call's map of every region in its patch (ADR
	// 0063): a call's picture, never a talkgroup's.
	Patch Kind = "patch"
)

// Group is a group as the rule reads it.
type Group struct {
	Name    string
	Artwork *string // its picture's ID
	// LEDColour is the group's own, or "" for none.
	LEDColour string
}

// Choice is what the rule reads of a talkgroup.
type Choice struct {
	// Name is the talkgroup's name as shown (R24).
	Name string
	// Artwork is its own picture's ID; Region the region it names.
	Artwork *string
	Region  *string
	// Groups are its groups, in their order.
	Groups []Group
	// LEDColour is its effective LED colour, for a tile when it has no
	// group of its own.
	LEDColour string
	// RegionVersion and Credit are the regions' (migration 00031).
	RegionVersion string
	Credit        string
}

// Picture is the picture a talkgroup gets.
type Picture struct {
	Kind Kind
	// Image is an uploaded picture's ID (Own and Logo).
	Image string
	// Region is the region drawn (MapOf), at RegionVersion.
	Region, RegionVersion string
	// Regions are the regions drawn together (Patch), at RegionVersion:
	// two or more, sorted, each once.
	Regions []string
	// names are every region of RegionVersion, sorted (Patch): a key
	// numbers the regions by their places in them.
	names []string
	// Initials and LEDColour are the tile's (Initials).
	Initials, LEDColour string
	// Alt is what the picture shows, in words, or "" when the talkgroup's
	// name beside it already says it: "Map of District 8", "North logo".
	Alt string
	// Credit is the map data's licence credit (MapOf, Patch), else "".
	Credit string
}

// Choose is the rule.
func Choose(c Choice) Picture {
	switch {
	case c.Artwork != nil:
		return Picture{Kind: Own, Image: *c.Artwork}
	case c.Region != nil && c.RegionVersion != "":
		return Picture{Kind: MapOf, Region: *c.Region, RegionVersion: c.RegionVersion,
			Alt: "Map of " + *c.Region, Credit: c.Credit}
	}
	for _, g := range c.Groups {
		if g.Artwork != nil {
			return Picture{Kind: Logo, Image: *g.Artwork, Alt: g.Name + " logo"}
		}
	}
	if len(c.Groups) > 0 {
		g := c.Groups[0]
		return Picture{Kind: Tile, Initials: Initials(g.Name), LEDColour: g.LEDColour}
	}
	return Picture{Kind: Tile, Initials: Initials(c.Name), LEDColour: c.LEDColour}
}

// Themed says whether the picture is drawn in each theme: a map and a
// tile are; an upload is the same in both.
func (p Picture) Themed() bool { return p.Kind == MapOf || p.Kind == Tile || p.Kind == Patch }

// Equal says whether two pictures are the same.
func (p Picture) Equal(o Picture) bool {
	return p.Kind == o.Kind && p.Image == o.Image && p.Region == o.Region && p.RegionVersion == o.RegionVersion &&
		slices.Equal(p.Regions, o.Regions) && p.Initials == o.Initials && p.LEDColour == o.LEDColour &&
		p.Alt == o.Alt && p.Credit == o.Credit
}

// Key is the picture's opaque name in a theme, a fingerprint of what it's
// drawn from, so it changes when the picture does (R120): the uploaded
// image's bytes, or the region's outlines, the tile's initials and colour,
// and the renderer's version. 32 hex digits; it says nothing of the
// talkgroup.
func (p Picture) Key(t Theme) string {
	var parts []string
	switch p.Kind {
	case Own, Logo:
		parts = []string{"image", p.Image}
	case MapOf:
		parts = []string{"map", RendererVersion, p.RegionVersion, p.Region, t.String()}
	case Patch:
		return p.patchKey(t)
	default:
		parts = []string{"initials", RendererVersion, p.Initials, p.LEDColour, t.String()}
	}
	s := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(s[:16])
}

// Source is where the renderer reads what it draws from: the gate, for
// the public's pictures, or the store, for the admin's previews.
type Source interface {
	// Image is an uploaded picture.
	Image(ctx context.Context, id string) (contentType string, data []byte, err error)
	// Regions are every region, at their version.
	Regions(ctx context.Context) (version string, regions []Region, err error)
}

// Renderer gives a picture's bytes: an upload's as kept, a map or a tile
// drawn, the last few of which it keeps, and the regions prepared at their
// version. Safe for concurrent use; it draws one picture at a time.
type Renderer struct {
	src Source

	mu      sync.Mutex
	version string
	m       *Map
	drawn   map[string][]byte
	order   []string
}

// maxDrawn is how many drawn pictures a renderer keeps: about 50 KB each.
const maxDrawn = 96

// NewRenderer reads from src.
func NewRenderer(src Source) *Renderer {
	return &Renderer{src: src, drawn: map[string][]byte{}}
}

// Bytes are a picture's, in a theme.
func (r *Renderer) Bytes(ctx context.Context, p Picture, t Theme) (string, []byte, error) {
	if p.Kind == Own || p.Kind == Logo {
		return r.src.Image(ctx, p.Image)
	}
	key := p.Key(t)
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.drawn[key]; ok {
		return PNG, b, nil
	}
	var b []byte
	var err error
	if p.Kind == MapOf || p.Kind == Patch {
		b, err = r.drawMap(ctx, p, t)
	} else {
		img, derr := DrawInitials(p.Initials, p.LEDColour, t, DrawnSide)
		if derr != nil {
			return "", nil, derr
		}
		b, err = encodePNG(img)
	}
	if err != nil {
		return "", nil, err
	}
	if len(r.order) >= maxDrawn {
		delete(r.drawn, r.order[0])
		r.order = r.order[1:]
	}
	r.drawn[key] = b
	r.order = append(r.order, key)
	return PNG, b, nil
}

func (r *Renderer) drawMap(ctx context.Context, p Picture, t Theme) ([]byte, error) {
	if r.m == nil || r.version != p.RegionVersion {
		v, regions, err := r.src.Regions(ctx)
		if err != nil {
			return nil, err
		}
		r.version, r.m = v, NewMap(regions)
	}
	if r.version != p.RegionVersion {
		// The regions changed since the picture was chosen: the old one
		// can't be drawn any more.
		return nil, ErrNoRegion
	}
	names := p.Regions
	if p.Kind == MapOf {
		names = []string{p.Region}
	}
	img, err := r.m.DrawAll(names, t, DrawnSide)
	if err != nil {
		return nil, err
	}
	return encodePNG(img)
}
