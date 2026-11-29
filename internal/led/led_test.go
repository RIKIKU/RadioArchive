package led

import (
	"math"
	"testing"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"red": "red", "Blue": "blue", " pink ": "pink", "none": "none", "NONE": "none",
		"#1b2a4a": "#1b2a4a", "#FFF4B0": "#fff4b0", "#AbCdEf": "#abcdef",
	} {
		if got, ok := Parse(in); !ok || got != want {
			t.Errorf("Parse(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "magenta", "#fff", "#1b2a4", "#1b2a4a0", "1b2a4a", "#1g2a4a", "rgb(1,2,3)", "# 1b2a4"} {
		if got, ok := Parse(in); ok {
			t.Errorf("Parse(%q) = %q, true; want refused", in, got)
		}
	}
}

func TestContrast(t *testing.T) {
	// WCAG's own ends: black on white is 21:1, a colour on itself 1:1.
	if c := Contrast(RGB{0, 0, 0}, RGB{255, 255, 255}); math.Abs(c-21) > 1e-9 {
		t.Errorf("black on white = %v", c)
	}
	if c := Contrast(RGB{18, 52, 86}, RGB{18, 52, 86}); c != 1 {
		t.Errorf("itself = %v", c)
	}
}

// The presets are ArchiveUx's tokens in each look and theme, measured
// there, so they're drawn as they are.
func TestPresetsAreTheirTokens(t *testing.T) {
	for _, p := range Presets {
		d := Draw(p)
		if len(d) != 4 {
			t.Fatalf("%s: %d colours", p, len(d))
		}
		for _, x := range d {
			want := Token(x.Look, "--led-"+p, x.Theme == "dark").String()
			if x.Colour != want || x.Adjusted || x.Contrast < MinContrast {
				t.Errorf("%s in %s %s: %+v; want %s as it is, at 3:1", p, x.Look, x.Theme, x, want)
			}
		}
	}
}

func TestNoneAndUnsetDrawNothing(t *testing.T) {
	for _, v := range []string{"", "none", "magenta"} {
		if Draw(v) != nil || Show(v) != nil {
			t.Errorf("%q draws something", v)
		}
		if _, ok := Colour(v, Harbour, false); ok {
			t.Errorf("%q has a colour", v)
		}
	}
}

// The fixed examples the web, the module and the Android app agree on
// (issue #196): they read these from the server, which works them out here.
func TestFixedExamples(t *testing.T) {
	for _, c := range []struct {
		what, in string
		want     Shown
		adjusted [4]bool
	}{
		{"a dark navy, lightened in the dark themes", "#1b2a4a",
			Shown{Harbour: Pair{"#1b2a4a", "#476dbc"}, Console: Pair{"#1b2a4a", "#4369b9"}},
			[4]bool{false, true, false, true}},
		{"a pale yellow, darkened in the light themes", "#fff4b0",
			Shown{Harbour: Pair{"#a08900", "#fff4b0"}, Console: Pair{"#a18a00", "#fff4b0"}},
			[4]bool{true, false, true, false}},
		{"a colour fine everywhere is left alone", "#d1408f",
			Shown{Harbour: Pair{"#d1408f", "#d1408f"}, Console: Pair{"#d1408f", "#d1408f"}},
			[4]bool{}},
	} {
		if got := Show(c.in); got == nil || *got != c.want {
			t.Errorf("%s: Show(%s) = %+v; want %+v", c.what, c.in, got, c.want)
		}
		for i, d := range Draw(c.in) {
			if d.Adjusted != c.adjusted[i] {
				t.Errorf("%s: %s %s adjusted = %v", c.what, d.Look, d.Theme, d.Adjusted)
			}
		}
	}
}

// Every colour reaches 3:1 on each surface in each look and theme; one that
// was moved kept its hue, and was moved no further than it had to be: one
// step of lightness back towards the colour given doesn't reach 3:1.
func TestAdjustReachesThreeToOneAndNoFurther(t *testing.T) {
	step := 1.0 / 255
	for r := 0; r < 256; r += 17 {
		for g := 0; g < 256; g += 17 {
			for b := 0; b < 256; b += 17 {
				given := RGB{uint8(r), uint8(g), uint8(b)}
				h, s, l := hsl(given)
				for _, look := range Looks {
					for _, dark := range []bool{false, true} {
						on, _ := surfacesOf(look, dark)
						got := Adjust(given, on)
						if c := lowest(got, on); c < MinContrast {
							t.Fatalf("%s in %s dark=%v: %s at %.3f:1", given, look, dark, got, c)
						}
						if got == given {
							continue
						}
						h2, s2, l2 := hsl(got)
						if s > 0.15 && s2 > 0.15 && l2 > 0.1 && l2 < 0.9 && hueApart(h, h2) > 6 {
							t.Errorf("%s in %s dark=%v: %s moved the hue %.1f° to %.1f°", given, look, dark, got, h, h2)
						}
						back := l2 + step
						if l2 > l {
							back = l2 - step
						}
						if v := fromHSL(h, s, back); v != got && lowest(v, on) >= MinContrast {
							t.Errorf("%s in %s dark=%v: %s, but %s nearer the colour given reaches 3:1 too", given, look, dark, got, v)
						}
					}
				}
			}
		}
	}
}

func hueApart(a, b float64) float64 {
	d := math.Abs(a - b)
	return math.Min(d, 360-d)
}

func TestColourAndShowAgree(t *testing.T) {
	s := Show("#1b2a4a")
	for look, p := range map[Look]Pair{Harbour: s.Harbour, Console: s.Console} {
		for dark, want := range map[bool]string{false: p.Light, true: p.Dark} {
			if c, ok := Colour("#1b2a4a", look, dark); !ok || c.String() != want {
				t.Errorf("Colour(%s, dark=%v) = %s; Show says %s", look, dark, c, want)
			}
		}
	}
}
