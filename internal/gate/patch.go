package gate

import "github.com/RIKIKU/RadioArchive/internal/artwork"

// A patched call's own picture (ADR 0063, amending 0061): when the public
// talkgroups of its patch name two or more different regions, one map of
// them all. Only talkgroups in the catalogue count, so a hidden or ignored
// one's region never shows; and a call whose patch has one isn't public
// anyway (R16, R32). The key reads back to its regions (artwork.PatchFromKey),
// and is served while every one of them is a public talkgroup's.

// CallArtwork is a call's own picture: its keys in the light theme and
// the dark, what it shows in words, and the map data's credit.
type CallArtwork struct {
	Light, Dark string
	Alt         string
	Credit      string
}

// patchArtwork is a call's own picture, nil when it shows its talkgroup's.
func (c *Catalogue) patchArtwork(system int64, talkgroup int32, patched []int32) *CallArtwork {
	if len(patched) == 0 || len(c.regions) < 2 {
		return nil
	}
	rs := make([]string, 0, len(patched)+1)
	for _, tg := range append([]int32{talkgroup}, patched...) {
		if t, ok := c.talkgroup(system, tg); ok && t.region != "" {
			rs = append(rs, t.region)
		}
	}
	p, ok := artwork.PatchOf(rs, c.regionNames, c.version, c.credit)
	if !ok {
		return nil
	}
	return &CallArtwork{Light: p.Key(artwork.Light), Dark: p.Key(artwork.Dark), Alt: p.Alt, Credit: p.Credit}
}

// patchByKey is the patch map a key names, while every region in it is a
// public talkgroup's and the regions are the key's version.
func (c *Catalogue) patchByKey(key string) (themed, bool) {
	rs, th, ok := artwork.PatchFromKey(key, c.regionNames, c.version)
	if !ok {
		return themed{}, false
	}
	for _, r := range rs {
		if !c.regions[r] {
			return themed{}, false
		}
	}
	p, ok := artwork.PatchOf(rs, c.regionNames, c.version, c.credit)
	if !ok || p.Key(th) != key {
		return themed{}, false
	}
	return themed{p, th}, true
}
