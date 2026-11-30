package artwork

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Suggesting a talkgroup's region from its name (R122; ADR 0061), for the
// admin to confirm: never set without them. "VF08 - Dispatch" is region
// "District 8"; "Dispatch North" is region "North". A talkgroup gets a
// suggestion only when one region fits it best.
//
// Regions come in families, one per agency (ADR 0065): "CFA District 8"
// and "CFA District 9" are family "cfa", "FRV Central" is "frv". A family
// learns its groups from the talkgroups the admin has already put in one
// of its regions, and its regions are suggested only for talkgroups in
// one of those groups, so another agency's "ICC CMD - Geelong" (talkgroup
// 34022) isn't "CFA District 22".

// Named is a talkgroup as the suggester reads it.
type Named struct {
	System int64
	ID     int32
	Label  string
	Name   string
	// Groups are its groups' names.
	Groups []string
	// Region is the region it names, or "" for none. A talkgroup that
	// names one gets no suggestion; it teaches its region's family its
	// groups.
	Region string
}

// Family is a region's family: the first word of its name, up to the
// first space, without the punctuation at its ends, in lower case.
// "CFA District 8" is "cfa", "FRV: Central" is "frv", and a region of
// one word ("North") is a family of its own.
func Family(region string) string {
	f := strings.Fields(region)
	if len(f) == 0 {
		return ""
	}
	return strings.ToLower(strings.TrimFunc(f[0], func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }))
}

// noGroup stands for "in no group" among a family's groups.
const noGroup = "\x00"

// families says which regions may be suggested for a talkgroup. A family
// whose regions no talkgroup names yet may be suggested for any (a new
// deployment still gets help); one that some do, only for talkgroups in
// one of their groups, or, when one of them is in no group, for
// talkgroups in no group.
func families(regions []string, talkgroups []Named) func(t Named, region int) bool {
	known := map[string]bool{}
	for _, r := range regions {
		known[r] = true
	}
	learned := map[string]map[string]bool{}
	for _, t := range talkgroups {
		if t.Region == "" || !known[t.Region] {
			continue
		}
		f := Family(t.Region)
		if learned[f] == nil {
			learned[f] = map[string]bool{}
		}
		if len(t.Groups) == 0 {
			learned[f][noGroup] = true
		}
		for _, g := range t.Groups {
			learned[f][g] = true
		}
	}
	fams := make([]string, len(regions))
	for i, r := range regions {
		fams[i] = Family(r)
	}
	return func(t Named, region int) bool {
		gs, ok := learned[fams[region]]
		if !ok {
			return true
		}
		if len(t.Groups) == 0 {
			return gs[noGroup]
		}
		return slices.ContainsFunc(t.Groups, func(g string) bool { return gs[g] })
	}
}

// Suggestion is a region for a talkgroup, and why.
type Suggestion struct {
	System int64
	ID     int32
	Region string
	// Why is the part of its label or name that matched: "08" or "North".
	Why string
}

// Suggest suggests regions for talkgroups, from the region names given.
// A region's name matches a talkgroup when every word of it that at most
// half the regions share ("District" is in all of them, "North" isn't) is a word of
// the talkgroup's label or name, or when the region's one number is the
// one number in them ("VF08" has 8, "District 8" is 8). Words win over
// numbers; a tie is no suggestion. Only talkgroups that name no region
// get one, and only from the regions their families allow (families).
func Suggest(regions []string, talkgroups []Named) []Suggestion {
	allowed := families(regions, talkgroups)
	common := map[string]int{}
	regionWords := make([][]string, len(regions))
	byNumber := map[int][]int{}
	for i, r := range regions {
		ws := words(r)
		seen := map[string]bool{}
		for _, w := range ws {
			if !seen[w] {
				seen[w] = true
				common[w]++
			}
		}
		if ns := numbers(r); len(ns) == 1 {
			byNumber[ns[0].n] = append(byNumber[ns[0].n], i)
		}
		regionWords[i] = ws
	}
	// A word in more than half the regions (and in more than one) names
	// none of them.
	shared := func(w string) bool { return common[w] > 1 && common[w]*2 > len(regions) }
	distinct := make([][]string, len(regions))
	for i, ws := range regionWords {
		for _, w := range ws {
			if !shared(w) && !slices.Contains(distinct[i], w) && !isDigits(w) {
				distinct[i] = append(distinct[i], w)
			}
		}
	}
	var out []Suggestion
	for _, t := range talkgroups {
		if t.Region != "" {
			continue
		}
		text := t.Label + " " + t.Name
		have := map[string]bool{}
		for _, w := range words(text) {
			have[w] = true
		}
		best, bestN, tie := -1, 0, false
		for i, ds := range distinct {
			if len(ds) == 0 || !allowed(t, i) {
				continue
			}
			all := true
			for _, w := range ds {
				if !have[w] {
					all = false
					break
				}
			}
			if !all {
				continue
			}
			switch {
			case len(ds) > bestN:
				best, bestN, tie = i, len(ds), false
			case len(ds) == bestN:
				tie = true
			}
		}
		if best >= 0 && !tie {
			out = append(out, Suggestion{System: t.System, ID: t.ID, Region: regions[best],
				Why: strings.Join(originalWords(text, distinct[best]), " ")})
			continue
		}
		if best >= 0 {
			continue
		}
		ns := numbers(text)
		distinctN := map[int]string{}
		for _, n := range ns {
			distinctN[n.n] = n.text
		}
		if len(distinctN) != 1 {
			continue
		}
		for n, txt := range distinctN {
			rs := slices.DeleteFunc(slices.Clone(byNumber[n]), func(i int) bool { return !allowed(t, i) })
			if len(rs) == 1 {
				out = append(out, Suggestion{System: t.System, ID: t.ID, Region: regions[rs[0]], Why: txt})
			}
		}
	}
	return out
}

// words are a text's words, in lower case: runs of letters, and runs of
// digits apart from them ("VF08" is "vf" and "08").
func words(s string) []string {
	var out []string
	var cur []rune
	kind := 0 // 1 letters, 2 digits
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for _, r := range s {
		k := 0
		switch {
		case unicode.IsLetter(r):
			k = 1
		case unicode.IsDigit(r):
			k = 2
		}
		if k != kind {
			flush()
			kind = k
		}
		if k != 0 {
			cur = append(cur, r)
		}
	}
	flush()
	return out
}

type number struct {
	n    int
	text string
}

// numbers are a text's whole numbers: runs of digits, leading zeros not
// counting ("08" is 8).
func numbers(s string) []number {
	var out []number
	for _, w := range words(s) {
		if isDigits(w) && len(w) <= 6 {
			n, err := strconv.Atoi(w)
			if err == nil {
				out = append(out, number{n, w})
			}
		}
	}
	return out
}

func isDigits(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsDigit(r) })
}

// originalWords are the words of text, as written, that are in ws.
func originalWords(text string, ws []string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		for _, w := range words(f) {
			if slices.Contains(ws, w) && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, w) }) {
				out = append(out, f)
				break
			}
		}
	}
	return out
}
