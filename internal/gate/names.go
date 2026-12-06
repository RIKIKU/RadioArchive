package gate

import (
	"strconv"
	"strings"
)

// A talkgroup's name as listeners see it (SPEC.md R24, R130; ADR 0076).
// Every public surface takes it from the catalogue, which makes it here,
// and nowhere else: the catalogue and its search, the fireground lookups,
// the live feed's events, recent calls, the call details, share-link
// previews and downloads.

// FiregroundShort is the short word a talkgroup named just "Fireground"
// is shown with, before its fireground channel number: "FGD 540" (R130).
const FiregroundShort = "FGD"

// ShownName is the name listeners see for a talkgroup (R24, R130): its
// name, else its label, else its ID; and, when it has a fireground channel
// number that name doesn't already hold, the number too. A name of exactly
// "Fireground" (any case, spaces round it ignored) becomes "FGD 540"; any
// other has " 540" added ("Strike Team 540"). The admin's own name is
// stored as typed: this is only how it's shown.
func ShownName(id int32, name, label string, fireground *int32) string {
	shown := displayName(id, name, label)
	if fireground == nil {
		return shown
	}
	n := strconv.Itoa(int(*fireground))
	switch {
	case holdsNumber(shown, n):
		return shown
	case strings.EqualFold(strings.TrimSpace(shown), "Fireground"):
		return FiregroundShort + " " + n
	}
	return shown + " " + n
}

// holdsNumber says whether s has the number n in it as a number of its
// own: "Fireground 540" and "FG540" hold 540, "Fireground 5400" doesn't.
func holdsNumber(s, n string) bool {
	digit := func(i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	for i := 0; i+len(n) <= len(s); i++ {
		if s[i:i+len(n)] == n && !digit(i-1) && !digit(i+len(n)) {
			return true
		}
	}
	return false
}

// firegroundKey is what a talkgroup with a fireground channel number is
// also found by in a search, "fireground 540", so "Fireground", the
// number and "Fireground 540" find it whatever it's shown as (R130).
func firegroundKey(fireground *int32) string {
	if fireground == nil {
		return ""
	}
	return "fireground " + strconv.Itoa(int(*fireground))
}
