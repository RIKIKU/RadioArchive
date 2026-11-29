// Package led is a talkgroup's, tag's, group's or system's LED colour
// (SPEC.md R22; ADR 0006, ADR 0062): one of ArchiveUx's preset names, none,
// or any #rrggbb, and how each look and theme draws it.
//
// A preset is ArchiveUx's token in each look and theme, measured there. Any
// other colour keeps its hue, and where it falls under 3:1 on a surface an
// LED is drawn on (--bg, --surface, --hover), its lightness is moved only
// as far as needed to reach 3:1, separately in each look and theme. The
// server works the four out here, once, and sends them (ADR 0062), so the
// web, the PowerShell module and the Android app draw the same colours.
package led

import (
	"fmt"
	"math"
	"strings"
	"sync"
)

// Look is one of ArchiveUx's looks.
type Look string

// The looks, the default first.
const (
	Harbour Look = "harbour"
	Console Look = "console"
)

// Looks are every look, in the order the four colours are given.
var Looks = []Look{Harbour, Console}

// None is an LED colour of "none": no LED, and not taken from anywhere else
// (ADR 0006).
const None = "none"

// Presets are ArchiveUx's named LED colours (its --led-<name> tokens), the
// one-tap choices.
var Presets = []string{"red", "orange", "yellow", "green", "cyan", "blue", "purple", "pink"}

// MinContrast is the least an LED's colour reaches against each surface
// it's drawn on: WCAG 1.4.11's 3:1 for a graphical object (owner: "WCAG AA
// it is").
const MinContrast = 3.0

// RGB is an sRGB colour.
type RGB struct{ R, G, B uint8 }

func (c RGB) String() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// ParseHex reads #rrggbb, in either case.
func ParseHex(s string) (RGB, bool) {
	if len(s) != 7 || s[0] != '#' {
		return RGB{}, false
	}
	var v [3]uint8
	for i := range 3 {
		hi, ok1 := hexDigit(s[1+2*i])
		lo, ok2 := hexDigit(s[2+2*i])
		if !ok1 || !ok2 {
			return RGB{}, false
		}
		v[i] = hi<<4 | lo
	}
	return RGB{v[0], v[1], v[2]}, true
}

func hexDigit(b byte) (uint8, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	}
	return 0, false
}

func mustHex(s string) RGB {
	c, ok := ParseHex(s)
	if !ok {
		panic("led: bad colour " + s)
	}
	return c
}

// IsPreset says whether s is one of the presets' names.
func IsPreset(s string) bool {
	for _, p := range Presets {
		if p == s {
			return true
		}
	}
	return false
}

// Parse reads an LED colour as the API, the import and the module give it:
// a preset's name, none, or #rrggbb, in any case. It answers the value as
// it's stored: a name in lower case, or #rrggbb in lower case.
func Parse(s string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(s))
	if v == None || IsPreset(v) {
		return v, true
	}
	if c, ok := ParseHex(v); ok {
		return c.String(), true
	}
	return "", false
}

// luminance is WCAG 2's relative luminance.
func luminance(c RGB) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

// Contrast is WCAG 2's contrast ratio of two colours, from 1 to 21.
func Contrast(a, b RGB) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// lowest is c's contrast with the surface it contrasts least with.
func lowest(c RGB, on []RGB) float64 {
	m := math.Inf(1)
	for _, s := range on {
		m = min(m, Contrast(c, s))
	}
	return m
}

// hsl is c's hue (0-360), saturation and lightness (0-1).
func hsl(c RGB) (h, s, l float64) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	hi, lo := max(r, g, b), min(r, g, b)
	l = (hi + lo) / 2
	d := hi - lo
	if d == 0 {
		return 0, 0, l
	}
	s = d / (1 - math.Abs(2*l-1))
	switch hi {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h, s, l
}

// fromHSL is the colour of a hue, saturation and lightness, rounded to
// whole sRGB values.
func fromHSL(h, s, l float64) RGB {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	v := func(f float64) uint8 { return uint8(math.Round(math.Min(1, math.Max(0, f+m)) * 255)) }
	return RGB{v(r), v(g), v(b)}
}

// Adjust is c as it's drawn on the surfaces on (one look and theme's): c
// itself when it reaches MinContrast against each, else c with its hue and
// saturation kept and its lightness moved, darker or lighter, only as far as
// needed to reach MinContrast against each. With the surfaces of a light
// theme it gets darker, with a dark theme's lighter. If no lightness
// reaches it (surfaces of mid lightness, which ArchiveUx's aren't), it's
// the lightness that comes closest.
func Adjust(c RGB, on []RGB) RGB {
	if lowest(c, on) >= MinContrast {
		return c
	}
	h, s, l := hsl(c)
	ok := func(x float64) bool { return lowest(fromHSL(h, s, x), on) >= MinContrast }
	var found []float64
	// Each sRGB channel only grows with HSL lightness, so contrast with a
	// lighter surface grows as the lightness falls and with a darker one as
	// it rises: the lightness nearest l that reaches it is found by halving.
	if ok(0) {
		lo, hi := 0.0, l // ok(lo), !ok(hi)
		for range 40 {
			mid := (lo + hi) / 2
			if ok(mid) {
				lo = mid
			} else {
				hi = mid
			}
		}
		found = append(found, lo)
	}
	if ok(1) {
		lo, hi := l, 1.0 // !ok(lo), ok(hi)
		for range 40 {
			mid := (lo + hi) / 2
			if ok(mid) {
				hi = mid
			} else {
				lo = mid
			}
		}
		found = append(found, hi)
	}
	if len(found) == 0 {
		best, bestC := c, lowest(c, on)
		for _, x := range []float64{0, 1} {
			if v := fromHSL(h, s, x); lowest(v, on) > bestC {
				best, bestC = v, lowest(v, on)
			}
		}
		return best
	}
	best := found[0]
	for _, x := range found[1:] {
		if math.Abs(x-l) < math.Abs(best-l) {
			best = x
		}
	}
	return fromHSL(h, s, best)
}

// Surfaces are the colours an LED is drawn on in one look and theme.
type Surfaces struct {
	Bg      string `json:"bg"`
	Surface string `json:"surface"`
	Hover   string `json:"hover"`
}

func surfacesOf(look Look, dark bool) ([]RGB, Surfaces) {
	on := make([]RGB, len(surfaceTokens))
	for i, n := range surfaceTokens {
		on[i] = Token(look, n, dark)
	}
	return on, Surfaces{Bg: on[0].String(), Surface: on[1].String(), Hover: on[2].String()}
}

// Drawn is an LED colour in one look and theme.
type Drawn struct {
	Look  Look   `json:"look"`
	Theme string `json:"theme"`
	// Colour is what's drawn: the preset's token, or the colour given,
	// adjusted when it had to be.
	Colour string `json:"colour"`
	// Adjusted says whether the colour given was moved to reach 3:1.
	Adjusted bool `json:"adjusted"`
	// Contrast is Colour's against the surface it contrasts least with,
	// rounded down to two places.
	Contrast float64  `json:"contrast"`
	Surfaces Surfaces `json:"surfaces"`
}

// drawn keeps the colours worked out, since a catalogue of 1,000
// talkgroups asks for the few colours a deployment uses again and again.
// It stops keeping more at maxDrawn, so colours only previewed can't grow
// it without end.
var (
	drawnMu sync.Mutex
	drawn   = map[string][]Drawn{}
)

const maxDrawn = 1024

// Draw is a stored LED colour in each look and theme: Harbour light and
// dark, then Console light and dark. It's nil for none, unset ("") or a
// value Parse refuses. The slice is shared: don't change it.
func Draw(value string) []Drawn {
	v, ok := Parse(value)
	if !ok || v == None {
		return nil
	}
	drawnMu.Lock()
	d, ok := drawn[v]
	drawnMu.Unlock()
	if ok {
		return d
	}
	d = draw(v)
	drawnMu.Lock()
	if len(drawn) < maxDrawn {
		drawn[v] = d
	}
	drawnMu.Unlock()
	return d
}

func draw(v string) []Drawn {
	out := make([]Drawn, 0, 4)
	for _, look := range Looks {
		for _, dark := range []bool{false, true} {
			var given RGB
			if IsPreset(v) {
				given = Token(look, "--led-"+v, dark)
			} else {
				given = mustHex(v)
			}
			on, surfaces := surfacesOf(look, dark)
			c := Adjust(given, on)
			theme := "light"
			if dark {
				theme = "dark"
			}
			out = append(out, Drawn{Look: look, Theme: theme, Colour: c.String(), Adjusted: c != given,
				Contrast: math.Floor(lowest(c, on)*100) / 100, Surfaces: surfaces})
		}
	}
	return out
}

// Pair is a colour in a look's light and dark themes.
type Pair struct {
	Light string `json:"light"`
	Dark  string `json:"dark"`
}

// Shown is an LED colour as each look and theme draws it, what clients
// draw (ADR 0062): catalogue.talkgroups[].led.console.dark, for one.
type Shown struct {
	Harbour Pair `json:"harbour"`
	Console Pair `json:"console"`
}

// Show is a stored LED colour as each look and theme draws it, or nil for
// none, unset or a value Parse refuses.
func Show(value string) *Shown {
	d := Draw(value)
	if d == nil {
		return nil
	}
	return &Shown{Harbour: Pair{d[0].Colour, d[1].Colour}, Console: Pair{d[2].Colour, d[3].Colour}}
}

// Colour is a stored LED colour as a look and theme draws it; false for
// none, unset or a value Parse refuses.
func Colour(value string, look Look, dark bool) (RGB, bool) {
	for _, d := range Draw(value) {
		if d.Look == look && (d.Theme == "dark") == dark {
			return mustHex(d.Colour), true
		}
	}
	return RGB{}, false
}
