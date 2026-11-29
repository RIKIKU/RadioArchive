package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/RIKIKU/RadioArchive/internal/gate"
	"github.com/RIKIKU/RadioArchive/internal/led"
	"github.com/RIKIKU/RadioArchive/internal/store"
	"github.com/RIKIKU/RadioArchive/internal/store/db"
)

// Groups, tags, and the settings talkgroups take from them (SPEC.md R22;
// ADR 0006).

// optional is a field a PATCH may leave out, set, or clear with null.
type optional[T any] struct {
	Set   bool // given, as a value or null
	Value *T   // nil when null or not given
}

func (o *optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		o.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// firegroundNumber is a fireground channel number (R100): a whole number,
// given as a JSON number or a string of digits, where leading zeros don't
// count ("041" is 41).
type firegroundNumber int32

func (n *firegroundNumber) UnmarshalJSON(b []byte) error {
	s := string(bytes.TrimSpace(b))
	if strings.HasPrefix(s, `"`) {
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
	}
	v, ok := gate.ParseFireground(s)
	if !ok {
		return errors.New("fireground_channel must be a whole number")
	}
	*n = firegroundNumber(v)
	return nil
}

// settingsFields are the alert, LED colour and sort order a talkgroup, tag,
// group or system may have of its own.
type settingsFields struct {
	Alert     optional[string] `json:"alert"`
	LEDColour optional[string] `json:"led_colour"`
	SortOrder *int32           `json:"sort_order"`
}

func (f settingsFields) check() error {
	return checkSettings(f.Alert.Value, f.LEDColour.Value)
}

// checkSettings checks an alert's name and an LED colour (a preset's name,
// none or #rrggbb, in any case; ADR 0062), either of which may be unset. It
// writes the colour back as it's stored.
func checkSettings(alert, colour *string) error {
	if alert != nil && !store.IsAlert(*alert) {
		return refuseAdmin(http.StatusBadRequest, "invalid_alert", "alert must be one of %s, or null.",
			strings.Join(store.Alerts, ", "))
	}
	if colour != nil {
		v, ok := led.Parse(*colour)
		if !ok {
			return refuseAdmin(http.StatusBadRequest, "invalid_led_colour",
				"led_colour must be a colour as #rrggbb, one of %s, none, or null.", strings.Join(led.Presets, ", "))
		}
		*colour = v // stored as Parse gives it: lower case
	}
	return nil
}

// LEDPreview is an LED colour as each look and theme draws it, with whether
// and where it was adjusted to reach 3:1: the admin page's preview (ADR
// 0062). Looks is empty for none.
type LEDPreview struct {
	Colour string      `json:"colour"`
	Looks  []led.Drawn `json:"looks"`
}

// ledPreview answers GET /led-colour?colour=: the colour (a preset's name,
// none or #rrggbb, as the settings take it) in each look and theme.
func (a *Admin) ledPreview(r *http.Request, _ string) (int, any, error) {
	v := r.URL.Query().Get("colour")
	if err := checkSettings(nil, &v); err != nil {
		return 0, nil, err
	}
	looks := led.Draw(v)
	if looks == nil {
		looks = []led.Drawn{}
	}
	return http.StatusOK, LEDPreview{Colour: v, Looks: looks}, nil
}

// showLED is a stored LED colour as each look and theme draws it, nil for
// unset or none.
func showLED(colour *string) *led.Shown {
	if colour == nil {
		return nil
	}
	return led.Show(*colour)
}

// Label is a group or a tag as the admin API shows it: its name and its own
// settings.
type Label struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Alert     *string `json:"alert"`
	LEDColour *string `json:"led_colour"`
	// LED is LEDColour as each look and theme draws it (ADR 0062), in
	// the API's answers only (shown).
	LED       *led.Shown `json:"led,omitempty"`
	SortOrder int32      `json:"sort_order"`
	// AlwaysShow is a tag's only: its talkgroups are never quiet (R115;
	// ADR 0054). Absent for a group.
	AlwaysShow *bool `json:"always_show,omitempty"`
	// Artwork is a group's only: its picture's ID, an agency's logo, which
	// its talkgroups with no picture or region of their own show (ADR
	// 0061). Absent for none, and for a tag.
	Artwork *string `json:"artwork,omitempty"`
}

func labelOf(id int64, name string, alert, colour *string, sort int32) Label {
	return Label{ID: id, Name: name, Alert: alert, LEDColour: colour, SortOrder: sort}
}

// shown is the label as the API answers with it, its LED drawn. What's
// audited and what an import reports leaves LED out: it follows from
// LEDColour, which says what changed.
func (l Label) shown() Label {
	l.LED = showLED(l.LEDColour)
	return l
}

func groupLabel(g db.Group) Label {
	l := labelOf(g.ID, g.Name, g.Alert, g.LedColour, g.SortOrder)
	l.Artwork = g.Artwork
	return l
}

// groupFields are a group's editable fields: a label's, and its picture,
// as an uploaded picture's ID, or null for none.
type groupFields struct {
	labelFields
	Artwork optional[string] `json:"artwork"`
}

// tagLabel is a tag, always show included.
func tagLabel(t db.Tag) Label {
	l := labelOf(t.ID, t.Name, t.Alert, t.LedColour, t.SortOrder)
	show := t.AlwaysShow
	l.AlwaysShow = &show
	return l
}

// tagFields are a tag's editable fields: a label's, and always show.
type tagFields struct {
	labelFields
	AlwaysShow *bool `json:"always_show"`
}

// labelFields are a group's or a tag's editable fields.
type labelFields struct {
	Name *string `json:"name"`
	settingsFields
}

func (f labelFields) check(kind string, required bool) error {
	if f.Name == nil && required {
		return refuseAdmin(http.StatusBadRequest, "name_required", "A %s needs a name.", kind)
	}
	if f.Name != nil {
		if err := text("name", *f.Name, 1, 100); err != nil {
			return err
		}
	}
	return f.settingsFields.check()
}

func nameTaken(err error, kind string, name *string) error {
	if code, _ := pgCode(err); code == "23505" && name != nil {
		return refuseAdmin(http.StatusConflict, kind+"_exists", "A %s named %q already exists.", kind, *name)
	}
	return dbErr(kind, err)
}

func (a *Admin) listGroups(r *http.Request, _ string) (int, any, error) {
	rows, err := a.st.ListGroups(r.Context())
	if err != nil {
		return 0, nil, dbErr("list groups", err)
	}
	out := make([]Label, 0, len(rows))
	for _, g := range rows {
		out = append(out, groupLabel(g).shown())
	}
	return http.StatusOK, out, nil
}

// groupErr explains a group's picture that isn't one, else as nameTaken.
func groupErr(err error, name *string) error {
	if code, constraint := pgCode(err); code == "23503" && constraint == "groups_artwork_fkey" {
		return refuseAdmin(http.StatusBadRequest, "unknown_artwork", "No picture has that ID. Upload one with PUT …/artwork.")
	}
	return nameTaken(err, "group", name)
}

func (a *Admin) createGroup(r *http.Request, who string) (int, any, error) {
	var in groupFields
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	if err := in.check("group", true); err != nil {
		return 0, nil, err
	}
	if err := checkArtworkID(in.Artwork.Value); err != nil {
		return 0, nil, err
	}
	p := db.CreateGroupParams{Name: *in.Name, Alert: in.Alert.Value, LedColour: in.LEDColour.Value, Artwork: in.Artwork.Value}
	if in.SortOrder != nil {
		p.SortOrder = *in.SortOrder
	}
	var out Label
	err := a.audited(r, func(q *db.Queries, au *store.Audit) error {
		g, err := q.CreateGroup(r.Context(), p)
		if err != nil {
			return groupErr(err, in.Name)
		}
		out = groupLabel(g)
		return au.Record(store.Change{Kind: store.AuditGroup, Thing: strconv.FormatInt(g.ID, 10), Label: g.Name, After: out})
	})
	if err != nil {
		return 0, nil, err
	}
	a.log.Info("admin created a group", "admin", who, "group", out.ID)
	return http.StatusCreated, out.shown(), nil
}

// patchLabel changes a group or a tag (kind), as get reads it and update
// writes it, audited.
func (a *Admin) patchLabel(r *http.Request, kind string, id int64, get func(*db.Queries) (Label, error),
	update func(*db.Queries) (Label, error), name *string) (Label, error) {
	var out Label
	thing := strconv.FormatInt(id, 10)
	notFound := refuseAdmin(http.StatusNotFound, kind+"_not_found", "No %s has ID %d.", kind, id)
	err := a.audited(r, func(q *db.Queries, au *store.Audit) error {
		if err := au.Lock(kind, thing); err != nil {
			return dbErr(kind, err)
		}
		was, err := get(q)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound
		}
		if err != nil {
			return dbErr(kind, err)
		}
		out, err = update(q)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound
		}
		if err != nil && kind == store.AuditGroup {
			return groupErr(err, name)
		}
		if err != nil {
			return nameTaken(err, kind, name)
		}
		if !equalPtr(was.Artwork, out.Artwork) {
			if _, err := q.DeleteUnusedArtwork(r.Context()); err != nil {
				return dbErr("artwork", err)
			}
		}
		return au.Record(store.Change{Kind: kind, Thing: thing, Label: out.Name, Before: was, After: out})
	})
	return out.shown(), err
}

func (a *Admin) patchGroup(r *http.Request, who string) (int, any, error) {
	id, err := pathInt(r, "group", math.MaxInt64)
	if err != nil {
		return 0, nil, err
	}
	var in groupFields
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	if err := in.check("group", false); err != nil {
		return 0, nil, err
	}
	if err := checkArtworkID(in.Artwork.Value); err != nil {
		return 0, nil, err
	}
	ctx := r.Context()
	out, err := a.patchLabel(r, store.AuditGroup, id,
		func(q *db.Queries) (Label, error) {
			g, err := q.GetGroup(ctx, id)
			return groupLabel(g), err
		},
		func(q *db.Queries) (Label, error) {
			g, err := q.UpdateGroup(ctx, db.UpdateGroupParams{ID: id, Name: in.Name, SortOrder: in.SortOrder,
				SetAlert: in.Alert.Set, Alert: in.Alert.Value, SetLedColour: in.LEDColour.Set, LedColour: in.LEDColour.Value,
				SetArtwork: in.Artwork.Set, Artwork: in.Artwork.Value})
			return groupLabel(g), err
		}, in.Name)
	if err != nil {
		return 0, nil, err
	}
	a.log.Info("admin changed a group", "admin", who, "group", id)
	return http.StatusOK, out, nil
}

func (a *Admin) listTags(r *http.Request, _ string) (int, any, error) {
	rows, err := a.st.ListTags(r.Context())
	if err != nil {
		return 0, nil, dbErr("list tags", err)
	}
	out := make([]Label, 0, len(rows))
	for _, t := range rows {
		out = append(out, tagLabel(t).shown())
	}
	return http.StatusOK, out, nil
}

func (a *Admin) patchTag(r *http.Request, who string) (int, any, error) {
	id, err := pathInt(r, "tag", math.MaxInt64)
	if err != nil {
		return 0, nil, err
	}
	var in tagFields
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	if err := in.check("tag", false); err != nil {
		return 0, nil, err
	}
	ctx := r.Context()
	out, err := a.patchLabel(r, store.AuditTag, id,
		func(q *db.Queries) (Label, error) {
			t, err := q.GetTag(ctx, id)
			return tagLabel(t), err
		},
		func(q *db.Queries) (Label, error) {
			t, err := q.UpdateTag(ctx, db.UpdateTagParams{ID: id, Name: in.Name, SortOrder: in.SortOrder,
				SetAlert: in.Alert.Set, Alert: in.Alert.Value, SetLedColour: in.LEDColour.Set, LedColour: in.LEDColour.Value,
				AlwaysShow: in.AlwaysShow})
			return tagLabel(t), err
		}, in.Name)
	if err != nil {
		return 0, nil, err
	}
	a.log.Info("admin changed a tag", "admin", who, "tag", id)
	return http.StatusOK, out, nil
}
