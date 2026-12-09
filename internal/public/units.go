package public

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Unit search (SPEC.md R26, R27, R32, R46; ADR 0019): the recent calls
// page's unit filter suggests radios by alias or radio ID, and range
// aliases by alias or by their radio IDs. It finds only radios heard on
// calls the public may have, and ranges with one of those in them, through
// the gate, so a radio or a range heard only on a hidden talkgroup answers
// as one never heard. Its answers name no talkgroup and no call.

// UnitSearchPath finds units by alias or radio ID: ?q=.
const UnitSearchPath = "/api/v1/units/search"

// FoundUnit is a unit a search found: a radio (ID) or a range alias (First
// and Last, both included). System is its system's ID, given only when
// there are several systems (R15), as the catalogue gives it. Alias is a
// radio's own alias, or the range's; null when a radio has none of its
// own. In is given for a radio with no unit of its own that a range alias
// covers: the alias its calls show it by.
type FoundUnit struct {
	System *int64  `json:"system,omitempty"`
	ID     *int64  `json:"id,omitempty"`
	First  *int64  `json:"first,omitempty"`
	Last   *int64  `json:"last,omitempty"`
	Alias  *string `json:"alias"`
	In     *string `json:"in,omitempty"`
}

// UnitSearchResponse is the units a search finds, best first, at most
// gate.MaxUnitsFound.
type UnitSearchResponse struct {
	Units []FoundUnit `json:"units"`
}

func (a *API) unitSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if len(q) > MaxQuery {
		writeJSON(w, http.StatusBadRequest, apiError{Code: "query_too_long",
			Message: fmt.Sprintf("Search for at most %d characters.", MaxQuery)})
		return
	}
	// The catalogue says whether there are several systems.
	c, err := a.g.Catalogue(r.Context())
	if err != nil {
		a.failed(w, r, err)
		return
	}
	us, err := a.g.SearchUnits(r.Context(), q)
	if err != nil {
		a.failed(w, r, err)
		return
	}
	ptr := func(v int64) *int64 { return &v }
	str := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	out := UnitSearchResponse{Units: make([]FoundUnit, 0, len(us))}
	for _, u := range us {
		f := FoundUnit{Alias: str(u.Alias), In: str(u.In)}
		if u.IsRange() {
			f.First, f.Last = ptr(u.First), ptr(u.Last)
		} else {
			f.ID = ptr(u.ID)
		}
		if len(c.Systems) > 1 {
			f.System = ptr(u.System)
		}
		out.Units = append(out.Units, f)
	}
	writeJSON(w, http.StatusOK, out)
}

// A radio's page (R131; issue #205, ADR 0077): what listeners may see of
// one radio heard on a public call, for its page, where a signed-in
// listener asks for its alias to be added, changed or deleted. Through the
// gate (R32): a radio heard only on hidden or ignored talkgroups, or never
// heard, answers the one 404, byte for byte.

// UnitPath is one radio: /api/v1/units/{unit}, where unit is its radio ID
// after its system's ID and a dot, "1.5001", as the recent calls' unit
// filter names one (ADR 0019); the ID alone, "5001", where the catalogue
// holds one system.
const UnitPath = "/api/v1/units/{unit}"

// UnitURL is the path of one radio's answer.
func UnitURL(system, unit int64) string {
	return fmt.Sprintf("/api/v1/units/%d.%d", system, unit)
}

// Unit is one radio as its page shows it. Alias is its own alias, null for
// none; In, for a radio with no unit of its own that a range alias covers,
// the alias its calls show it by.
type Unit struct {
	System UnitSystem `json:"system"`
	ID     int64      `json:"id"`
	Alias  *string    `json:"alias"`
	In     *string    `json:"in,omitempty"`
}

// UnitSystem is the radio's system, named for its page.
type UnitSystem struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	Name  string `json:"name"`
}

// unitUnavailable is the one answer for a radio listeners aren't shown.
var unitUnavailable = apiError{Code: "unit_unavailable", Message: "This unit isn't available."}

func (a *API) unit(w http.ResponseWriter, r *http.Request) {
	c, err := a.g.Catalogue(r.Context())
	if err != nil {
		a.failed(w, r, err)
		return
	}
	// "1.5001", or "5001" where the catalogue holds one system.
	var sys, id int64
	var err1, err2 error
	if s, u, ok := strings.Cut(r.PathValue("unit"), "."); ok {
		sys, err1 = strconv.ParseInt(s, 10, 64)
		id, err2 = strconv.ParseInt(u, 10, 64)
	} else if len(c.Systems) == 1 {
		sys = c.Systems[0].ID
		id, err2 = strconv.ParseInt(s, 10, 64)
	}
	if err1 != nil || err2 != nil || sys <= 0 || id <= 0 {
		writeJSON(w, http.StatusNotFound, unitUnavailable)
		return
	}
	h, ok, err := a.g.UnitHeard(r.Context(), sys, id)
	if err != nil {
		a.failed(w, r, err)
		return
	}
	if !ok {
		writeJSON(w, http.StatusNotFound, unitUnavailable)
		return
	}
	out := Unit{ID: h.ID, System: UnitSystem{ID: sys}}
	for _, s := range c.Systems {
		if s.ID == sys {
			out.System.Label, out.System.Name = s.Label, s.Name
		}
	}
	if h.Alias != "" {
		out.Alias = &h.Alias
	}
	if h.In != "" {
		out.In = &h.In
	}
	writeJSON(w, http.StatusOK, out)
}
