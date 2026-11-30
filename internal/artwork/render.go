package artwork

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	"github.com/RIKIKU/RadioArchive/internal/led"
)

// RendererVersion is the drawing's version: the map and initials
// pictures' URLs carry it, so a change to how they're drawn is new URLs,
// never a cached old picture under a new look.
const RendererVersion = "1"

// PatchRendererVersion is a patch map's drawing version (ADR 0063), in its
// key as RendererVersion is in a region map's URL. 2: the borders between
// a patch's regions drawn strong, so adjacent districts read as two.
const PatchRendererVersion = "2"

// DrawnSide is the side of a picture the server draws: what Android Auto
// and the phone show at most, and plenty for the web's small square.
const DrawnSide = 512

// ErrNoRegion is a map asked for a region the map doesn't have.
var ErrNoRegion = errors.New("no such region")

// pt is a point projected: x east, y south, in degrees of latitude.
type pt struct{ x, y float64 }

type box struct{ x0, y0, x1, y1 float64 }

func (b box) w() float64 { return b.x1 - b.x0 }
func (b box) h() float64 { return b.y1 - b.y0 }
func (b box) overlaps(o box) bool {
	return b.x0 <= o.x1 && o.x0 <= b.x1 && b.y0 <= o.y1 && o.y0 <= b.y1
}
func (b box) grow(d float64) box { return box{b.x0 - d, b.y0 - d, b.x1 + d, b.y1 + d} }
func (b box) area() float64      { return max(0, b.w()) * max(0, b.h()) }
func (b box) and(o box) box {
	return box{max(b.x0, o.x0), max(b.y0, o.y0), min(b.x1, o.x1), min(b.y1, o.y1)}
}
func (b box) has(p pt) bool { return p.x >= b.x0 && p.x <= b.x1 && p.y >= b.y0 && p.y <= b.y1 }

func boxOf(polys [][][]pt) box {
	b := box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range polys {
		for _, r := range p {
			for _, c := range r {
				b.x0, b.y0 = min(b.x0, c.x), min(b.y0, c.y)
				b.x1, b.y1 = max(b.x1, c.x), max(b.y1, c.y)
			}
		}
	}
	return b
}

type prepared struct {
	name  string
	polys [][][]pt // polygons, rings, points
	b     box
}

// Map is a set of regions ready to draw: projected, with the land's edge
// (a state's border and coast, where no other region is) found.
type Map struct {
	regions []prepared
	byName  map[string]int
	b       box
	edge    []pt // points along the land's outer edge
}

// NewMap prepares regions for drawing, in an equirectangular projection
// about their middle latitude: true enough at a state's scale.
func NewMap(regions []Region) *Map {
	m := &Map{byName: map[string]int{}}
	lat := bounds{}
	for _, r := range regions {
		for _, p := range r.Polygons {
			for _, ring := range p {
				for _, c := range ring {
					lat.add(c)
				}
			}
		}
	}
	k := math.Cos((lat.y0 + lat.y1) / 2 * math.Pi / 180)
	for _, r := range regions {
		pr := prepared{name: r.Name}
		for _, p := range r.Polygons {
			var poly [][]pt
			for _, ring := range p {
				out := make([]pt, len(ring))
				for i, c := range ring {
					out[i] = pt{c[0] * k, -c[1]}
				}
				poly = append(poly, out)
			}
			pr.polys = append(pr.polys, poly)
		}
		pr.b = boxOf(pr.polys)
		m.byName[r.Name] = len(m.regions)
		m.regions = append(m.regions, pr)
	}
	if len(m.regions) > 0 {
		m.b = m.regions[0].b
		for _, r := range m.regions[1:] {
			m.b = box{min(m.b.x0, r.b.x0), min(m.b.y0, r.b.y0), max(m.b.x1, r.b.x1), max(m.b.y1, r.b.y1)}
		}
		m.edge = m.findEdge()
	}
	return m
}

// Has says whether the map has a region.
func (m *Map) Has(name string) bool { _, ok := m.byName[name]; return ok }

// extent is the map's longer side.
func (m *Map) extent() float64 { return max(m.b.w(), m.b.h()) }

// findEdge draws every region on a coarse grid, and keeps the middle of
// each land cell beside a cell of no land: the land's outer edge, which
// two regions' slightly different simplified shared borders don't make.
func (m *Map) findEdge() []pt {
	const cells = 256
	side := m.extent() / cells
	if !(side > 0) {
		return nil
	}
	w := int(math.Ceil(m.b.w()/side)) + 2
	h := int(math.Ceil(m.b.h()/side)) + 2
	origin := pt{m.b.x0 - side, m.b.y0 - side}
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	z := vector.NewRasterizer(w, h)
	tf := func(p pt) (float32, float32) {
		return float32((p.x - origin.x) / side), float32((p.y - origin.y) / side)
	}
	for _, r := range m.regions {
		for _, poly := range r.polys {
			addRings(z, poly, tf)
		}
	}
	z.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	land := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < w && y < h && mask.Pix[y*mask.Stride+x] > 0
	}
	var out []pt
	for y := range h {
		for x := range w {
			if land(x, y) && (!land(x-1, y) || !land(x+1, y) || !land(x, y-1) || !land(x, y+1)) {
				out = append(out, pt{origin.x + (float64(x)+0.5)*side, origin.y + (float64(y)+0.5)*side})
			}
		}
	}
	return out
}

// neighbours are the regions whose outline comes within a 200th of the
// map's size of the region's.
func (m *Map) neighbours(i int) []int {
	t := m.regions[i]
	d := m.extent() / 200
	cell := d * 4
	type key struct{ x, y int }
	grid := map[key][][2]pt{}
	at := func(p pt) key { return key{int(math.Floor(p.x / cell)), int(math.Floor(p.y / cell))} }
	for _, poly := range t.polys {
		for _, ring := range poly {
			for j := range ring {
				a, b := ring[j], ring[(j+1)%len(ring)]
				ka, kb := at(a), at(b)
				for x := min(ka.x, kb.x); x <= max(ka.x, kb.x); x++ {
					for y := min(ka.y, kb.y); y <= max(ka.y, kb.y); y++ {
						grid[key{x, y}] = append(grid[key{x, y}], [2]pt{a, b})
					}
				}
			}
		}
	}
	near := t.b.grow(d)
	var out []int
	for j, o := range m.regions {
		if j == i || !o.b.overlaps(near) {
			continue
		}
		found := false
		for _, poly := range o.polys {
			for _, ring := range poly {
				for _, p := range ring {
					if !near.has(p) {
						continue
					}
					k := at(p)
					for dx := -1; dx <= 1 && !found; dx++ {
						for dy := -1; dy <= 1 && !found; dy++ {
							for _, s := range grid[key{k.x + dx, k.y + dy}] {
								if segDist2(Point{p.x, p.y}, Point{s[0].x, s[0].y}, Point{s[1].x, s[1].y}) <= d*d {
									found = true
									break
								}
							}
						}
					}
					if found {
						break
					}
				}
				if found {
					break
				}
			}
			if found {
				break
			}
		}
		if found {
			out = append(out, j)
		}
	}
	return out
}

// frame is the square a region's map shows (ADR 0061; the owner: zoomed
// out far enough to see part of the state's border or half of the
// adjoining district): centred on the region, which fills about 45 %
// of it, then widened a fifth at a time until it shows some of the land's
// outer edge or half of a neighbour, or the whole map.
func (m *Map) frame(i int, nb []int) box { return m.frameOf([]int{i}, nb) }

// frameOf is frame for several regions drawn together, a patch's (ADR
// 0063): the same, about the box around them all.
func (m *Map) frameOf(is []int, nb []int) box {
	t := m.regions[is[0]].b
	for _, i := range is[1:] {
		b := m.regions[i].b
		t = box{min(t.x0, b.x0), min(t.y0, b.y0), max(t.x1, b.x1), max(t.y1, b.y1)}
	}
	cx, cy := (t.x0+t.x1)/2, (t.y0+t.y1)/2
	s := max(t.w(), t.h(), m.extent()/40) / 0.45
	whole := m.extent() * 1.1
	sq := func(s float64) box { return box{cx - s/2, cy - s/2, cx + s/2, cy + s/2} }
	for s < whole {
		f := sq(s)
		inner := f.grow(-s * 0.05)
		for _, p := range m.edge {
			if inner.has(p) {
				return f
			}
		}
		for _, j := range nb {
			b := m.regions[j].b
			if b.area() > 0 && b.and(f).area() >= b.area()/2 {
				return f
			}
		}
		s *= 1.2
	}
	// The whole map, centred on it.
	cx, cy = (m.b.x0+m.b.x1)/2, (m.b.y0+m.b.y1)/2
	return sq(whole)
}

// Draw draws a region's map: the region filled in the accent, its
// neighbours outlined, the other regions' borders faint, and the land's
// outer edge (a state's border and coast) strong, on the page's colour.
func (m *Map) Draw(name string, theme Theme, size int) (*image.NRGBA, error) {
	return m.DrawAll([]string{name}, theme, size)
}

// DrawAll draws several regions on one map, a patch's (ADR 0063): each
// filled in the accent and outlined, so the borders between them show,
// framed as one region's map is about the box around them all, their
// neighbours (those not drawn) outlined.
func (m *Map) DrawAll(names []string, theme Theme, size int) (*image.NRGBA, error) {
	if len(names) == 0 {
		return nil, ErrNoRegion
	}
	is := make([]int, 0, len(names))
	for _, n := range names {
		i, ok := m.byName[n]
		if !ok {
			return nil, ErrNoRegion
		}
		if !slices.Contains(is, i) {
			is = append(is, i)
		}
	}
	var nb []int
	for _, i := range is {
		for _, j := range m.neighbours(i) {
			if !slices.Contains(is, j) && !slices.Contains(nb, j) {
				nb = append(nb, j)
			}
		}
	}
	slices.Sort(nb)
	f := m.frameOf(is, nb)
	scale := float64(size) / f.w()
	tf := func(p pt) (float32, float32) {
		return float32((p.x - f.x0) * scale), float32((p.y - f.y0) * scale)
	}
	u := float64(size) / DrawnSide
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	fill(dst, token("--bg", theme))
	clip := box{-4 * u, -4 * u, float64(size) + 4*u, float64(size) + 4*u}
	pen := &painter{dst: dst, z: vector.NewRasterizer(size, size), tf: tf, clip: clip}
	all := make([]int, len(m.regions))
	for j := range all {
		all[j] = j
	}
	// The land's edge: a wide line under the land, of which only the half
	// outside it stays.
	pen.stroke(m.rings(all), 5*u, token("--fg", theme))
	pen.fill(m.polys(all), token("--surface", theme))
	pen.stroke(m.rings(all), 1*u, token("--control-border", theme))
	pen.stroke(m.rings(nb), 2*u, token("--muted", theme))
	pen.fill(m.polys(is), token("--accent", theme))
	// A patch's regions are outlined strong, so the border between two
	// adjacent districts shows as clearly as the land's edge (owner,
	// 2026-11-30: on the car's dark map D8 and D13 read as one shape). One
	// region's map is drawn as before.
	outline := 1.5 * u
	if len(is) > 1 {
		outline = 3.5 * u
	}
	pen.stroke(m.rings(is), outline, token("--fg", theme))
	return dst, nil
}

func (m *Map) polys(is []int) [][][]pt {
	var out [][][]pt
	for _, i := range is {
		out = append(out, m.regions[i].polys...)
	}
	return out
}

func (m *Map) rings(is []int) [][]pt {
	var out [][]pt
	for _, i := range is {
		for _, p := range m.regions[i].polys {
			out = append(out, p...)
		}
	}
	return out
}

// painter fills and strokes on dst through the rasterizer, in pixels.
type painter struct {
	dst  *image.NRGBA
	z    *vector.Rasterizer
	tf   func(pt) (float32, float32)
	clip box
}

func (p *painter) paint(c color.NRGBA) {
	p.z.DrawOp = draw.Over
	p.z.Draw(p.dst, p.dst.Bounds(), image.NewUniform(c), image.Point{})
	b := p.dst.Bounds()
	p.z.Reset(b.Dx(), b.Dy())
}

func (p *painter) px(c pt) pt {
	x, y := p.tf(c)
	return pt{float64(x), float64(y)}
}

func (p *painter) fill(polys [][][]pt, c color.NRGBA) {
	for _, poly := range polys {
		var rings [][]pt
		for _, r := range poly {
			px := make([]pt, len(r))
			for i, q := range r {
				px[i] = p.px(q)
			}
			rings = append(rings, clipRing(px, p.clip))
		}
		addRings(p.z, rings, nil)
	}
	p.paint(c)
}

// stroke draws each ring's line, width pixels wide, with round joins: a
// quad per segment and a disc per point, all wound the same way, which the
// rasterizer unions.
func (p *painter) stroke(rings [][]pt, width float64, c color.NRGBA) {
	hw := width / 2
	for _, r := range rings {
		for i := range r {
			a, b := p.px(r[i]), p.px(r[(i+1)%len(r)])
			a, b, ok := clipSeg(a, b, p.clip.grow(width))
			if !ok {
				continue
			}
			dx, dy := b.x-a.x, b.y-a.y
			l := math.Hypot(dx, dy)
			if l > 0 {
				nx, ny := -dy/l*hw, dx/l*hw
				quad := []pt{{a.x + nx, a.y + ny}, {b.x + nx, b.y + ny}, {b.x - nx, b.y - ny}, {a.x - nx, a.y - ny}}
				addRing(p.z, quad, nil, true)
			}
			if hw >= 0.6 {
				addRing(p.z, disc(a, hw), nil, true)
			}
		}
	}
	p.paint(c)
}

func disc(c pt, r float64) []pt {
	const n = 10
	out := make([]pt, n)
	for i := range n {
		a := float64(i) * 2 * math.Pi / n
		out[i] = pt{c.x + r*math.Cos(a), c.y + r*math.Sin(a)}
	}
	return out
}

func signedArea(r []pt) float64 {
	a := 0.0
	for i := range r {
		p, q := r[i], r[(i+1)%len(r)]
		a += p.x*q.y - q.x*p.y
	}
	return a / 2
}

// addRings adds a polygon: its outer ring wound one way and its holes the
// other, as the rasterizer's accumulation needs.
func addRings(z *vector.Rasterizer, rings [][]pt, tf func(pt) (float32, float32)) {
	for i, r := range rings {
		addRing(z, r, tf, i == 0)
	}
}

func addRing(z *vector.Rasterizer, r []pt, tf func(pt) (float32, float32), outer bool) {
	if len(r) < 3 {
		return
	}
	pos := signedArea(r) > 0
	at := func(i int) (float32, float32) {
		if pos != outer {
			i = len(r) - 1 - i
		}
		if tf != nil {
			return tf(r[i])
		}
		return float32(r[i].x), float32(r[i].y)
	}
	x, y := at(0)
	z.MoveTo(x, y)
	for i := 1; i < len(r); i++ {
		x, y := at(i)
		z.LineTo(x, y)
	}
	z.ClosePath()
}

// clipRing clips a ring to a box (Sutherland-Hodgman), so the rasterizer
// only ever sees points near the picture.
func clipRing(r []pt, b box) []pt {
	edges := []struct {
		in  func(pt) bool
		cut func(a, c pt) pt
	}{
		{func(p pt) bool { return p.x >= b.x0 }, func(a, c pt) pt { return lerpX(a, c, b.x0) }},
		{func(p pt) bool { return p.x <= b.x1 }, func(a, c pt) pt { return lerpX(a, c, b.x1) }},
		{func(p pt) bool { return p.y >= b.y0 }, func(a, c pt) pt { return lerpY(a, c, b.y0) }},
		{func(p pt) bool { return p.y <= b.y1 }, func(a, c pt) pt { return lerpY(a, c, b.y1) }},
	}
	out := r
	for _, e := range edges {
		if len(out) == 0 {
			return nil
		}
		in := out
		out = make([]pt, 0, len(in)+4)
		for i := range in {
			cur, prev := in[i], in[(i+len(in)-1)%len(in)]
			switch {
			case e.in(cur) && e.in(prev):
				out = append(out, cur)
			case e.in(cur):
				out = append(out, e.cut(prev, cur), cur)
			case e.in(prev):
				out = append(out, e.cut(prev, cur))
			}
		}
	}
	return out
}

func lerpX(a, c pt, x float64) pt {
	t := (x - a.x) / (c.x - a.x)
	return pt{x, a.y + t*(c.y-a.y)}
}

func lerpY(a, c pt, y float64) pt {
	t := (y - a.y) / (c.y - a.y)
	return pt{a.x + t*(c.x-a.x), y}
}

// clipSeg clips a segment to a box (Liang-Barsky).
func clipSeg(a, b pt, bx box) (pt, pt, bool) {
	t0, t1 := 0.0, 1.0
	dx, dy := b.x-a.x, b.y-a.y
	for _, e := range [][2]float64{{-dx, a.x - bx.x0}, {dx, bx.x1 - a.x}, {-dy, a.y - bx.y0}, {dy, bx.y1 - a.y}} {
		p, q := e[0], e[1]
		if p == 0 {
			if q < 0 {
				return a, b, false
			}
			continue
		}
		t := q / p
		if p < 0 {
			if t > t1 {
				return a, b, false
			}
			t0 = max(t0, t)
		} else {
			if t < t0 {
				return a, b, false
			}
			t1 = min(t1, t)
		}
	}
	return pt{a.x + t0*dx, a.y + t0*dy}, pt{a.x + t1*dx, a.y + t1*dy}, true
}

// The initials tile, the picture of last resort (ADR 0061): a group's
// initials on its LED colour, or on the accent's soft fill when it has
// none.

// Initials are a name's: a short word in capitals as it is (up to 3
// letters, "EFS"), else the first letters of its first three words, else
// a single word's first two letters. Digits count as letters.
func Initials(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		return "?"
	}
	up := func(s string) string { return strings.ToUpper(s) }
	if len(words) == 1 {
		w := []rune(words[0])
		if len(w) <= 3 {
			return up(string(w))
		}
		return up(string(w[:2]))
	}
	var b strings.Builder
	for _, w := range words[:min(3, len(words))] {
		b.WriteRune([]rune(w)[0])
	}
	return up(b.String())
}

var (
	faceOnce sync.Once
	faceFont *opentype.Font
	faceErr  error
)

// DrawInitials draws initials on a square of side size, on an LED colour
// (a preset's name or #rrggbb) as Harbour draws it (package led), or on the
// accent's soft fill for none ("").
func DrawInitials(initials, colour string, theme Theme, size int) (*image.NRGBA, error) {
	faceOnce.Do(func() { faceFont, faceErr = opentype.Parse(gobold.TTF) })
	if faceErr != nil {
		return nil, faceErr
	}
	bg, fg := token("--accent-soft", theme), token("--accent-soft-fg", theme)
	if c, ok := led.Colour(colour, led.Harbour, theme == Dark); ok {
		bg = color.NRGBA{c.R, c.G, c.B, 0xff}
		// An LED's colour is at least 3:1 on the page's surfaces (dark in
		// the light theme, bright in the dark, adjusted where a colour
		// given wasn't), so the page's own colour on it reads at large
		// text's 3:1 or better in every case.
		fg = token("--surface", theme)
		if theme == Dark {
			fg = token("--bg", theme)
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	fill(dst, bg)
	runes := []rune(initials)
	pts := float64(size) * 0.42
	if len(runes) >= 3 {
		pts = float64(size) * 0.3
	}
	face, err := opentype.NewFace(faceFont, &opentype.FaceOptions{Size: pts, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	d := &font.Drawer{Dst: dst, Src: image.NewUniform(fg), Face: face}
	bnd, _ := d.BoundString(initials)
	w := bnd.Max.X - bnd.Min.X
	h := bnd.Max.Y - bnd.Min.Y
	half := fixed.I(size) / 2
	d.Dot = fixed.Point26_6{X: half - w/2 - bnd.Min.X, Y: half - h/2 - bnd.Min.Y}
	d.DrawString(initials)
	return dst, nil
}

// encodePNG is a drawn picture's bytes.
func encodePNG(m image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
