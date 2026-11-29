package led

// The colours an LED is measured against and the presets' own, as
// ArchiveUx's tokens give them (R80) in each look, light and dark: the
// values of the archiveux release web/package.json pins.
// web/scripts/check-tokens.mjs reads this file and fails while a value here
// isn't the token's in that look (ArchiveUx rule 1.6: no colour of the
// app's own). An LED is drawn on the page (--bg), on a panel or the dock
// (--surface) and on a row under the pointer (--hover), the three ArchiveUx
// measures its own LED colours on (contrast/pairs.json, led-*).
//
//	look, token: light, dark
var tokens = []token{
	{Harbour, "--bg", "#f6f8f7", "#0f1614"},
	{Harbour, "--surface", "#ffffff", "#151f1c"},
	{Harbour, "--hover", "#eaf1ee", "#1b2925"},
	{Harbour, "--led-red", "#c8302b", "#ff6b61"},
	{Harbour, "--led-orange", "#b35600", "#ff9f43"},
	{Harbour, "--led-yellow", "#8f6f00", "#f2d03b"},
	{Harbour, "--led-green", "#2a7d3c", "#5fd37a"},
	{Harbour, "--led-cyan", "#007c88", "#3fd0e0"},
	{Harbour, "--led-blue", "#2e67d1", "#6fa3ff"},
	{Harbour, "--led-purple", "#8148c0", "#b98cff"},
	{Harbour, "--led-pink", "#b8337f", "#ff7ac8"},
	{Console, "--bg", "#ffffff", "#141414"},
	{Console, "--surface", "#f1f1f0", "#1c1c1c"},
	{Console, "--hover", "#f2f2f2", "#222222"},
	{Console, "--led-red", "#c8302b", "#ff6b61"},
	{Console, "--led-orange", "#b35600", "#ff9f43"},
	{Console, "--led-yellow", "#8f6f00", "#f2d03b"},
	{Console, "--led-green", "#2a7d3c", "#5fd37a"},
	{Console, "--led-cyan", "#007c88", "#3fd0e0"},
	{Console, "--led-blue", "#2e67d1", "#6fa3ff"},
	{Console, "--led-purple", "#8148c0", "#b98cff"},
	{Console, "--led-pink", "#b8337f", "#ff7ac8"},
}

type token struct {
	look        Look
	name        string
	light, dark string
}

// surfaceTokens are the ones an LED is drawn on.
var surfaceTokens = []string{"--bg", "--surface", "--hover"}

// Token is a token's colour in a look and theme. A name not in the table is
// the programmer's mistake, found by any test that draws.
func Token(look Look, name string, dark bool) RGB {
	for _, t := range tokens {
		if t.look == look && t.name == name {
			if dark {
				return mustHex(t.dark)
			}
			return mustHex(t.light)
		}
	}
	panic("led: no token " + name + " in " + string(look))
}
