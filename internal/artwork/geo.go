package artwork

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Regions (ADR 0061): the places talkgroups name, from a GeoJSON
// FeatureCollection the admin uploads (RFC 7946: longitude and latitude),
// such as a fire service's districts from a state's open data. Each
// feature with a Polygon or MultiPolygon is a region, named by one of its
// properties; features of the same name are one region. The outlines are
// simplified for drawing as they're read, one feature at a time, so a
// file of tens of megabytes never sits in memory whole.

// The limits on a regions upload.
const (
	// MaxRegionsBytes is the largest GeoJSON file.
	MaxRegionsBytes = 64 << 20
	// MaxRegions is the most regions one file may give.
	MaxRegions = 500
	// MaxRegionPoints is the most points one region keeps once simplified,
	// and MaxFeaturePoints the most one feature may have before.
	MaxRegionPoints  = 20_000
	MaxFeaturePoints = 5_000_000
	// MaxRegionName is a region name's longest, in bytes.
	MaxRegionName = 100
	// MaxCredit is the longest credit, in bytes.
	MaxCredit = 300
)

// Point is a longitude and a latitude, in degrees.
type Point [2]float64

// Ring is a closed line of points: the first is not repeated at the end.
type Ring []Point

// Polygon is an outer ring and its holes.
type Polygon []Ring

// Region is a named place's outline.
type Region struct {
	Name     string
	Polygons []Polygon
}

// ErrRegions is a GeoJSON file that can't be read as regions.
var ErrRegions = errors.New("the file can't be read as regions")

func regionsErr(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrRegions, fmt.Sprintf(format, a...))
}

// RegionFile is what a GeoJSON file gave.
type RegionFile struct {
	// Regions, by name.
	Regions []Region
	// NameProperty is the property the regions are named by; Properties
	// are every property a feature has, by name, so the admin can choose
	// another.
	NameProperty string
	Properties   []string
	// Skipped is how many features had no Polygon or MultiPolygon, or no
	// name.
	Skipped int
}

type feature struct {
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties"`
	Geometry   *struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	} `json:"geometry"`
}

type read struct {
	names    map[string]string // property → value as text, of strings and numbers
	polygons []Polygon
}

// ReadRegions reads a GeoJSON FeatureCollection, naming each region by
// nameProperty, or, when that's "", by the property that names every
// feature differently, preferring one called name.
func ReadRegions(r io.Reader, nameProperty string) (RegionFile, error) {
	dec := json.NewDecoder(io.LimitReader(r, MaxRegionsBytes+1))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return RegionFile{}, regionsErr("it isn't a GeoJSON FeatureCollection")
	}
	var feats []read
	props := map[string]bool{}
	sawType, sawFeatures := false, false
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return RegionFile{}, regionsErr("it isn't valid JSON")
		}
		key, _ := t.(string)
		switch key {
		case "type":
			var ty string
			if err := dec.Decode(&ty); err != nil || ty != "FeatureCollection" {
				return RegionFile{}, regionsErr(`its "type" isn't "FeatureCollection"`)
			}
			sawType = true
		case "features":
			if t, err := dec.Token(); err != nil || t != json.Delim('[') {
				return RegionFile{}, regionsErr(`its "features" isn't a list`)
			}
			sawFeatures = true
			for dec.More() {
				var f feature
				if err := dec.Decode(&f); err != nil {
					return RegionFile{}, regionsErr("feature %d isn't valid GeoJSON", len(feats)+1)
				}
				x, err := readFeature(f, len(feats)+1)
				if err != nil {
					return RegionFile{}, err
				}
				for k := range x.names {
					props[k] = true
				}
				feats = append(feats, x)
				if len(feats) > 50*MaxRegions {
					return RegionFile{}, regionsErr("it has more than %d features", 50*MaxRegions)
				}
			}
			if _, err := dec.Token(); err != nil {
				return RegionFile{}, regionsErr("it isn't valid JSON")
			}
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return RegionFile{}, regionsErr("it isn't valid JSON")
			}
		}
	}
	if dec.InputOffset() > MaxRegionsBytes {
		return RegionFile{}, regionsErr("it's over %d MB", MaxRegionsBytes>>20)
	}
	if !sawType || !sawFeatures {
		return RegionFile{}, regionsErr("it isn't a GeoJSON FeatureCollection")
	}
	out := RegionFile{Properties: sortedKeys(props)}
	if nameProperty == "" {
		nameProperty = pickName(feats, out.Properties)
	}
	if nameProperty == "" {
		return RegionFile{}, regionsErr("no property names its features")
	}
	if !props[nameProperty] {
		return RegionFile{}, regionsErr("no feature has the property %q", nameProperty)
	}
	out.NameProperty = nameProperty
	by := map[string]*Region{}
	for _, f := range feats {
		name := cleanName(f.names[nameProperty])
		if name == "" || len(f.polygons) == 0 {
			out.Skipped++
			continue
		}
		if len(name) > MaxRegionName {
			return RegionFile{}, regionsErr("the region name %q is over %d characters", name[:40]+"…", MaxRegionName)
		}
		reg := by[name]
		if reg == nil {
			reg = &Region{Name: name}
			by[name] = reg
		}
		reg.Polygons = append(reg.Polygons, f.polygons...)
	}
	if len(by) == 0 {
		return RegionFile{}, regionsErr("no feature is a named Polygon or MultiPolygon")
	}
	if len(by) > MaxRegions {
		return RegionFile{}, regionsErr("it has %d regions; at most %d", len(by), MaxRegions)
	}
	for _, reg := range by {
		if n := reg.points(); n > MaxRegionPoints {
			return RegionFile{}, regionsErr("the region %q has %d points once simplified; at most %d", reg.Name, n, MaxRegionPoints)
		}
		out.Regions = append(out.Regions, *reg)
	}
	slices.SortFunc(out.Regions, func(a, b Region) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// cleanName is a property's value as a region's name: trimmed, with no
// control characters.
func cleanName(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

// pickName is the property that names every named feature differently
// (several features of a name are one region, so uniqueness is counted
// over the names' polygons' features that have it): one called name (or
// ending in name) first, then the one with the most distinct values.
func pickName(feats []read, props []string) string {
	best, bestScore := "", -1
	for _, p := range props {
		distinct := map[string]bool{}
		for _, f := range feats {
			if v := cleanName(f.names[p]); v != "" {
				distinct[v] = true
			}
		}
		if len(distinct) < 2 && len(feats) > 1 {
			continue
		}
		score := len(distinct) * 4
		if l := strings.ToLower(p); l == "name" || strings.HasSuffix(l, "name") || strings.HasSuffix(l, "_name") {
			score += 1 << 20
		}
		if score > bestScore {
			best, bestScore = p, score
		}
	}
	return best
}

// readFeature reads one feature's names and polygons, simplified.
func readFeature(f feature, n int) (read, error) {
	x := read{names: map[string]string{}}
	for k, v := range f.Properties {
		switch v := v.(type) {
		case string:
			x.names[k] = v
		case float64:
			x.names[k] = strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	if f.Geometry == nil {
		return x, nil
	}
	var polys [][][][]float64
	switch f.Geometry.Type {
	case "Polygon":
		var p [][][]float64
		if err := json.Unmarshal(f.Geometry.Coordinates, &p); err != nil {
			return read{}, regionsErr("feature %d's Polygon isn't valid", n)
		}
		polys = [][][][]float64{p}
	case "MultiPolygon":
		if err := json.Unmarshal(f.Geometry.Coordinates, &polys); err != nil {
			return read{}, regionsErr("feature %d's MultiPolygon isn't valid", n)
		}
	default:
		return x, nil
	}
	total := 0
	var all []Polygon
	for _, p := range polys {
		var poly Polygon
		for _, r := range p {
			total += len(r)
			if total > MaxFeaturePoints {
				return read{}, regionsErr("feature %d has over %d points", n, MaxFeaturePoints)
			}
			ring := make(Ring, 0, len(r))
			for _, c := range r {
				if len(c) < 2 || math.IsNaN(c[0]) || math.IsNaN(c[1]) || c[0] < -180 || c[0] > 180 || c[1] < -90 || c[1] > 90 {
					return read{}, regionsErr("feature %d's coordinates aren't longitude and latitude (RFC 7946); save the file in WGS 84 (EPSG:4326)", n)
				}
				ring = append(ring, Point{c[0], c[1]})
			}
			poly = append(poly, ring)
		}
		all = append(all, poly)
	}
	x.polygons = simplifyAll(all)
	return x, nil
}

// simplifyAll drops a feature's detail finer than its 1/1,500th: about a
// third of a pixel on its map, which is about 2.2 times its size across
// 512 pixels. Rings smaller than that go.
func simplifyAll(polys []Polygon) []Polygon {
	b := bounds{}
	for _, p := range polys {
		for _, r := range p {
			for _, c := range r {
				b.add(c)
			}
		}
	}
	eps := max(b.w(), b.h()) / 1500
	var out []Polygon
	for _, p := range polys {
		var keep Polygon
		for i, r := range p {
			r = closedOff(r)
			rb := bounds{}
			for _, c := range r {
				rb.add(c)
			}
			if len(r) < 3 || max(rb.w(), rb.h()) < eps*2 {
				if i == 0 {
					break // the polygon's outer ring is too small: all of it goes
				}
				continue
			}
			s := simplify(r, eps)
			if len(s) >= 3 {
				keep = append(keep, s)
			} else if i == 0 {
				break
			}
		}
		if len(keep) > 0 {
			out = append(out, keep)
		}
	}
	return out
}

// closedOff drops a ring's repeated last point.
func closedOff(r Ring) Ring {
	if len(r) > 1 && r[0] == r[len(r)-1] {
		return r[:len(r)-1]
	}
	return r
}

// simplify is Douglas-Peucker over a closed ring, split at its first point
// and the point farthest from it, with each point rounded to six places
// (about 10 cm).
func simplify(r Ring, eps float64) Ring {
	if len(r) < 4 {
		return roundRing(r)
	}
	far, fd := 0, -1.0
	for i, c := range r {
		if d := dist2(c, r[0]); d > fd {
			far, fd = i, d
		}
	}
	keep := make([]bool, len(r))
	keep[0], keep[far] = true, true
	dp(r, 0, far, eps*eps, keep)
	dp(append(r[far:len(r):len(r)], r[0]), 0, len(r)-far, eps*eps, keep[far:])
	var out Ring
	for i, c := range r {
		if keep[i] {
			out = append(out, c)
		}
	}
	return roundRing(out)
}

// dp marks the points of pts[a..b] to keep. keep may be one shorter than
// pts when pts ends with the ring's first point again.
func dp(pts []Point, a, b int, eps2 float64, keep []bool) {
	type span struct{ a, b int }
	stack := []span{{a, b}}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if s.b-s.a < 2 {
			continue
		}
		far, fd := -1, eps2
		for i := s.a + 1; i < s.b; i++ {
			if d := segDist2(pts[i], pts[s.a], pts[s.b]); d > fd {
				far, fd = i, d
			}
		}
		if far < 0 {
			continue
		}
		if far < len(keep) {
			keep[far] = true
		}
		stack = append(stack, span{s.a, far}, span{far, s.b})
	}
}

func roundRing(r Ring) Ring {
	out := make(Ring, 0, len(r))
	for _, c := range r {
		p := Point{math.Round(c[0]*1e6) / 1e6, math.Round(c[1]*1e6) / 1e6}
		if len(out) == 0 || out[len(out)-1] != p {
			out = append(out, p)
		}
	}
	if len(out) > 1 && out[0] == out[len(out)-1] {
		out = out[:len(out)-1]
	}
	return out
}

func dist2(a, b Point) float64 {
	dx, dy := a[0]-b[0], a[1]-b[1]
	return dx*dx + dy*dy
}

// segDist2 is the squared distance from p to the segment a-b.
func segDist2(p, a, b Point) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	l := dx*dx + dy*dy
	if l == 0 {
		return dist2(p, a)
	}
	t := ((p[0]-a[0])*dx + (p[1]-a[1])*dy) / l
	t = max(0, min(1, t))
	return dist2(p, Point{a[0] + t*dx, a[1] + t*dy})
}

func (r Region) points() int {
	n := 0
	for _, p := range r.Polygons {
		for _, ring := range p {
			n += len(ring)
		}
	}
	return n
}

// GeometryJSON is a region's outline as kept (migration 00031): its
// MultiPolygon's coordinates, each ring closed as RFC 7946 has them, in
// the shortest form of each number, so the same outline is always the
// same bytes.
func (r Region) GeometryJSON() []byte {
	var b bytes.Buffer
	num := func(v float64) { b.WriteString(strconv.FormatFloat(v, 'f', -1, 64)) }
	b.WriteByte('[')
	for i, p := range r.Polygons {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('[')
		for j, ring := range p {
			if j > 0 {
				b.WriteByte(',')
			}
			b.WriteByte('[')
			for k, c := range append(ring[:len(ring):len(ring)], ring[0]) {
				if k > 0 {
					b.WriteByte(',')
				}
				b.WriteByte('[')
				num(c[0])
				b.WriteByte(',')
				num(c[1])
				b.WriteByte(']')
			}
			b.WriteByte(']')
		}
		b.WriteByte(']')
	}
	b.WriteByte(']')
	return b.Bytes()
}

// RegionOf reads a region as kept, or as a setup's import gives it: its
// MultiPolygon's coordinates in longitude and latitude, checked, not
// simplified again, so an export imported exports the same bytes.
func RegionOf(name string, geometry []byte) (Region, error) {
	if n := cleanName(name); n != name || n == "" || len(n) > MaxRegionName {
		return Region{}, regionsErr("a region's name is 1-%d characters, with no leading or trailing space", MaxRegionName)
	}
	var polys [][][][]float64
	if err := json.Unmarshal(geometry, &polys); err != nil {
		return Region{}, regionsErr("the region %q's geometry isn't a MultiPolygon's coordinates", name)
	}
	reg := Region{Name: name}
	total := 0
	for _, p := range polys {
		var poly Polygon
		for _, r := range p {
			total += len(r)
			if total > MaxRegionPoints+len(p)*len(polys) {
				return Region{}, regionsErr("the region %q has over %d points", name, MaxRegionPoints)
			}
			ring := make(Ring, 0, len(r))
			for _, c := range r {
				if len(c) != 2 || c[0] < -180 || c[0] > 180 || c[1] < -90 || c[1] > 90 {
					return Region{}, regionsErr("the region %q's coordinates aren't longitude and latitude", name)
				}
				ring = append(ring, Point{c[0], c[1]})
			}
			ring = closedOff(ring)
			if len(ring) < 3 {
				return Region{}, regionsErr("the region %q has a ring of fewer than 3 points", name)
			}
			poly = append(poly, ring)
		}
		if len(poly) == 0 {
			return Region{}, regionsErr("the region %q has a polygon with no rings", name)
		}
		reg.Polygons = append(reg.Polygons, poly)
	}
	if len(reg.Polygons) == 0 {
		return Region{}, regionsErr("the region %q has no polygons", name)
	}
	return reg, nil
}

// Version fingerprints a set of regions, by name, as kept: the map
// pictures' URLs carry it (ADR 0061), so new outlines are new URLs.
func Version(regions []Region) string {
	if len(regions) == 0 {
		return ""
	}
	h := sha256.New()
	rs := slices.Clone(regions)
	slices.SortFunc(rs, func(a, b Region) int { return strings.Compare(a.Name, b.Name) })
	for _, r := range rs {
		h.Write([]byte(r.Name))
		h.Write([]byte{0})
		h.Write(r.GeometryJSON())
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// bounds is a box around points.
type bounds struct {
	x0, y0, x1, y1 float64
	set            bool
}

func (b *bounds) add(p Point) {
	if !b.set {
		b.x0, b.y0, b.x1, b.y1, b.set = p[0], p[1], p[0], p[1], true
		return
	}
	b.x0, b.y0 = min(b.x0, p[0]), min(b.y0, p[1])
	b.x1, b.y1 = max(b.x1, p[0]), max(b.y1, p[1])
}

func (b bounds) w() float64 { return b.x1 - b.x0 }
func (b bounds) h() float64 { return b.y1 - b.y0 }
