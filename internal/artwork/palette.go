package artwork

import (
	"fmt"
	"image/color"
)

// Theme is the look's light or dark: the map and the initials tile are
// drawn in each, in the app's colours.
type Theme int

// The themes.
const (
	Light Theme = iota
	Dark
)

func (t Theme) String() string {
	if t == Dark {
		return "dark"
	}
	return "light"
}

// ParseTheme reads "light" or "dark".
func ParseTheme(s string) (Theme, bool) {
	switch s {
	case "light":
		return Light, true
	case "dark":
		return Dark, true
	}
	return Light, false
}

// The colours the server draws in are ArchiveUx's tokens (R80), in its
// default look, Harbour, light and dark: the values of the archiveux
// release web/package.json pins. web/scripts/check-tokens.mjs reads this
// file and fails while a value here isn't the token's (ArchiveUx rule
// 1.6: no colour of the app's own). A picture is one image for both
// looks, so it's drawn in Harbour's.
//
//	token: light, dark
var tokens = map[string][2]string{
	"--bg":             {"#f6f8f7", "#0f1614"},
	"--surface":        {"#ffffff", "#151f1c"},
	"--fg":             {"#13201b", "#e4ece8"},
	"--muted":          {"#4b5c55", "#a3b4ad"},
	"--control-border": {"#73867f", "#74897f"},
	"--accent":         {"#1b6a46", "#74d4a3"},
	"--accent-soft":    {"#dbeee4", "#1c3a2d"},
	"--accent-soft-fg": {"#0d3a25", "#bdeed3"},
	"--led-red":        {"#c8302b", "#ff6b61"},
	"--led-orange":     {"#b35600", "#ff9f43"},
	"--led-yellow":     {"#8f6f00", "#f2d03b"},
	"--led-green":      {"#2a7d3c", "#5fd37a"},
	"--led-cyan":       {"#007c88", "#3fd0e0"},
	"--led-blue":       {"#2e67d1", "#6fa3ff"},
	"--led-purple":     {"#8148c0", "#b98cff"},
	"--led-pink":       {"#b8337f", "#ff7ac8"},
}

// token is a token's colour in a theme. A name not in the table is the
// programmer's mistake, found by any test that draws.
func token(name string, t Theme) color.NRGBA {
	v, ok := tokens[name]
	if !ok {
		panic(fmt.Sprintf("artwork: no token %s", name))
	}
	return hexColour(v[t])
}

func hexColour(s string) color.NRGBA {
	var r, g, b uint8
	if _, err := fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b); err != nil {
		panic(fmt.Sprintf("artwork: bad colour %s", s))
	}
	return color.NRGBA{r, g, b, 0xff}
}
