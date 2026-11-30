package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/RIKIKU/RadioArchive/internal/artwork"
	"github.com/RIKIKU/RadioArchive/internal/store"
	"github.com/RIKIKU/RadioArchive/internal/store/db"
)

// Call artwork, the admin's half (SPEC.md R118-R123; issue #195, ADR
// 0061): uploading a talkgroup's or a group's picture, the regions'
// GeoJSON and their credit, suggesting talkgroups' regions, and previews
// of any talkgroup's picture, hidden ones too, as the public would get it
// were it public. Every change is audited; previews aren't, and aren't
// cached (an admin's browser may be shared, as with recordings, R34).

// uploads lets one upload be decoded at a time: an image decodes to tens
// of megabytes, and a GeoJSON file streams through its simplifier, within
// the API's 256 MB (section 7).
var uploads = make(chan struct{}, 1)

func oneUpload(ctx context.Context) (func(), error) {
	select {
	case uploads <- struct{}{}:
		return func() { <-uploads }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// storeArt is the store as the admin renderer's source.
type storeArt struct{ st *store.Store }

func (s storeArt) Image(ctx context.Context, id string) (string, []byte, error) {
	row, err := s.st.GetArtwork(ctx, id)
	if err != nil {
		return "", nil, err
	}
	return row.ContentType, row.Data, nil
}

func (s storeArt) Regions(ctx context.Context) (string, []artwork.Region, error) {
	tx, err := s.st.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	m, err := q.GetRegionMap(ctx)
	if err != nil {
		return "", nil, err
	}
	rows, err := q.ListRegions(ctx)
	if err != nil {
		return "", nil, err
	}
	out := make([]artwork.Region, 0, len(rows))
	for _, r := range rows {
		reg, err := artwork.RegionOf(r.Name, r.Geometry)
		if err != nil {
			return "", nil, err
		}
		out = append(out, reg)
	}
	return m.Version, out, nil
}

// ArtworkImage is an uploaded picture as kept.
type ArtworkImage struct {
	ID          string `json:"id"`
	ContentType string `json:"content_type"`
	Size        int    `json:"size"`
	// SourceWidth, SourceHeight and Format are the upload's.
	SourceWidth  int    `json:"source_width"`
	SourceHeight int    `json:"source_height"`
	Format       string `json:"format"`
}

// ArtworkUpload is an upload's answer: the picture kept, what the admin
// page says of it (smaller than ideal, not square), and the talkgroup or
// group with it.
type ArtworkUpload struct {
	Image     ArtworkImage `json:"image"`
	Notes     []string     `json:"notes"`
	Talkgroup *Talkgroup   `json:"talkgroup,omitempty"`
	Group     *Label       `json:"group,omitempty"`
}

// readUpload normalizes the request's body as a picture (artwork.Normalize).
func readUpload(r *http.Request) (artwork.Image, error) {
	b, err := io.ReadAll(io.LimitReader(r.Body, artwork.MaxUploadBytes+1))
	if err != nil {
		return artwork.Image{}, refuseAdmin(http.StatusBadRequest, "invalid_body", "Couldn't read the upload.")
	}
	if len(b) > artwork.MaxUploadBytes {
		return artwork.Image{}, refuseAdmin(http.StatusRequestEntityTooLarge, "artwork_too_big",
			"A picture is at most %d MB.", artwork.MaxUploadBytes>>20)
	}
	release, err := oneUpload(r.Context())
	if err != nil {
		return artwork.Image{}, err
	}
	defer release()
	im, err := artwork.Normalize(b)
	switch {
	case errors.Is(err, artwork.ErrUnsupported):
		return im, refuseAdmin(http.StatusUnsupportedMediaType, "artwork_unsupported", "Upload a PNG, JPEG, WebP or SVG picture.")
	case errors.Is(err, artwork.ErrTooBig):
		return im, refuseAdmin(http.StatusRequestEntityTooLarge, "artwork_too_big", "That picture is too big: %s.", err)
	case err != nil:
		return im, refuseAdmin(http.StatusUnprocessableEntity, "artwork_unreadable", "That picture couldn't be read: %s.", err)
	}
	return im, nil
}

func imageOf(im artwork.Image) ArtworkImage {
	return ArtworkImage{ID: im.ID, ContentType: im.ContentType, Size: im.Size, SourceWidth: im.SourceWidth,
		SourceHeight: im.SourceHeight, Format: im.Format}
}

// putTalkgroupArtwork is PUT .../talkgroups/{talkgroup}/artwork: the
// body is the picture. A talkgroup's own picture beats its region's map
// and its groups' logos (R119).
func (a *Admin) putTalkgroupArtwork(r *http.Request, who string) (int, any, error) {
	sys, tg, err := talkgroupPath(r)
	if err != nil {
		return 0, nil, err
	}
	im, err := readUpload(r)
	if err != nil {
		return 0, nil, err
	}
	t, err := a.setTalkgroupArtwork(r, sys, tg, &im)
	if err != nil {
		return 0, nil, err
	}
	a.log.Info("admin uploaded a talkgroup's picture", "admin", who, "system", sys, "talkgroup", tg)
	notes := im.Notes()
	if notes == nil {
		notes = []string{}
	}
	return http.StatusOK, ArtworkUpload{Image: imageOf(im), Notes: notes, Talkgroup: &t}, nil
}

// deleteTalkgroupArtwork takes a talkgroup's own picture away.
func (a *Admin) deleteTalkgroupArtwork(r *http.Request, who string) (int, any, error) {
	sys, tg, err := talkgroupPath(r)
	if err != nil {
		return 0, nil, err
	}
	t, err := a.setTalkgroupArtwork(r, sys, tg, nil)
	if err != nil {
		return 0, nil, err
	}
	a.log.Info("admin removed a talkgroup's picture", "admin", who, "system", sys, "talkgroup", tg)
	return http.StatusOK, t, nil
}

func (a *Admin) setTalkgroupArtwork(r *http.Request, sys int64, tg int32, im *artwork.Image) (Talkgroup, error) {
	ctx := r.Context()
	var out Talkgroup
	err := a.audited(r, func(q *db.Queries, au *store.Audit) error {
		thing := talkgroupThing(sys, tg)
		if err := au.Lock(store.AuditTalkgroup, thing); err != nil {
			return dbErr("talkgroup", err)
		}
		was, err := q.GetTalkgroup(ctx, db.GetTalkgroupParams{SystemID: sys, TalkgroupID: tg})
		if errors.Is(err, pgx.ErrNoRows) {
			return refuseAdmin(http.StatusNotFound, "talkgroup_not_found", "System %d has no talkgroup %d.", sys, tg)
		}
		if err != nil {
			return dbErr("talkgroup", err)
		}
		var id *string
		if im != nil {
			if err := q.PutArtwork(ctx, db.PutArtworkParams{ID: im.ID, ContentType: im.ContentType,
				Size: int32(im.Size), Data: im.Data}); err != nil {
				return dbErr("artwork", err)
			}
			id = &im.ID
		}
		if _, err := q.SetTalkgroupArtwork(ctx, db.SetTalkgroupArtworkParams{Artwork: id, SystemID: sys, TalkgroupID: tg}); err != nil {
			return dbErr("talkgroup", err)
		}
		if _, err := q.DeleteUnusedArtwork(ctx); err != nil {
			return dbErr("artwork", err)
		}
		now, err := q.GetTalkgroup(ctx, db.GetTalkgroupParams{SystemID: sys, TalkgroupID: tg})
		if err != nil {
			return dbErr("talkgroup", err)
		}
		before := talkgroupOf(was).audited()
		out = talkgroupOf(now)
		label, err := a.talkgroupLabel(ctx, q, sys, tg, out.Label)
		if err != nil {
			return err
		}
		return au.Record(store.Change{Kind: store.AuditTalkgroup, Thing: thing, Label: label,
			Before: before, After: out.audited()})
	})
	return out, err
}

// talkgroupLabel is a talkgroup as the audit log names it: "EX 1001 DISP N".
func (a *Admin) talkgroupLabel(ctx context.Context, q *db.Queries, sys int64, tg int32, label string) (string, error) {
	s, err := q.GetSystem(ctx, sys)
	if err != nil {
		return "", dbErr("system", err)
	}
	out := fmt.Sprintf("%s %d", s.Label, tg)
	if label != "" {
		out += " " + label
	}
	return out, nil
}

// putGroupArtwork is PUT /groups/{group}/artwork: an agency's logo, the
// picture its talkgroups with none of their own, and no region, show.
func (a *Admin) putGroupArtwork(r *http.Request, who string) (int, any, error) {
	id, err := pathInt(r, "group", math.MaxInt64)
	if err != nil {
		return 0, nil, err
	}
	im, err := readUpload(r)
	if err != nil {
		return 0, nil, err
	}
	g, err := a.setGroupArtwork(r, id, &im)
	if err != nil {
		return 0, nil, err
	}
	a.log.Info("admin uploaded a group's picture", "admin", who, "group", id)
	notes := im.Notes()
	if notes == nil {
		notes = []string{}
	}
	return http.StatusOK, ArtworkUpload{Image: imageOf(im), Notes: notes, Group: &g}, nil
}

func (a *Admin) deleteGroupArtwork(r *http.Request, who string) (int, any, error) {
	id, err := pathInt(r, "group", math.MaxInt64)
	if err != nil {
		return 0, nil, err
	}
	g, err := a.setGroupArtwork(r, id, nil)
	if err != nil {
		return 0, nil, err
	}
	a.log.Info("admin removed a group's picture", "admin", who, "group", id)
	return http.StatusOK, g, nil
}

func (a *Admin) setGroupArtwork(r *http.Request, id int64, im *artwork.Image) (Label, error) {
	ctx := r.Context()
	var out Label
	err := a.audited(r, func(q *db.Queries, au *store.Audit) error {
		thing := strconv.FormatInt(id, 10)
		if err := au.Lock(store.AuditGroup, thing); err != nil {
			return dbErr("group", err)
		}
		was, err := q.GetGroup(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return refuseAdmin(http.StatusNotFound, "group_not_found", "No group has ID %d.", id)
		}
		if err != nil {
			return dbErr("group", err)
		}
		var art *string
		if im != nil {
			if err := q.PutArtwork(ctx, db.PutArtworkParams{ID: im.ID, ContentType: im.ContentType,
				Size: int32(im.Size), Data: im.Data}); err != nil {
				return dbErr("artwork", err)
			}
			art = &im.ID
		}
		g, err := q.SetGroupArtwork(ctx, db.SetGroupArtworkParams{Artwork: art, ID: id})
		if err != nil {
			return dbErr("group", err)
		}
		if _, err := q.DeleteUnusedArtwork(ctx); err != nil {
			return dbErr("artwork", err)
		}
		out = groupLabel(g)
		return au.Record(store.Change{Kind: store.AuditGroup, Thing: thing, Label: g.Name, Before: groupLabel(was), After: out})
	})
	return out.shown(), err
}

// getGroupArtwork is a group's picture, as kept.
func (a *Admin) getGroupArtwork(w http.ResponseWriter, r *http.Request, _ string) {
	id, err := pathInt(r, "group", math.MaxInt64)
	notFound := func() {
		writeJSON(w, http.StatusNotFound, adminError{Code: "artwork_not_found", Message: "That group has no picture."})
	}
	if err != nil {
		notFound()
		return
	}
	g, err := a.st.GetGroup(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && g.Artwork == nil) {
		notFound()
		return
	}
	if err != nil {
		a.imageFailed(w, err)
		return
	}
	ct, b, err := storeArt{a.st}.Image(r.Context(), *g.Artwork)
	if err != nil {
		a.imageFailed(w, err)
		return
	}
	writeImage(w, r, ct, b)
}

func (a *Admin) imageFailed(w http.ResponseWriter, err error) {
	a.log.Error("admin picture failed", "error", store.SafeError(err))
	writeJSON(w, http.StatusInternalServerError, adminError{Code: "internal", Message: "Something went wrong."})
}

// writeImage answers a preview: not cached, as an admin's answers aren't.
func writeImage(w http.ResponseWriter, r *http.Request, ct string, b []byte) {
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(b)
	}
}

// Picture is GET .../talkgroups/{talkgroup}/picture: which picture the
// talkgroup gets (R119) and why, with its preview's paths in each theme.
type Picture struct {
	// Kind is talkgroup (its own), region (its region's map), group (a
	// group's logo) or initials (a tile of its group's initials).
	Kind string `json:"kind"`
	// From says where it comes from, in words.
	From string `json:"from"`
	Alt  string `json:"alt"`
	// Credit is the map data's credit, for a map.
	Credit *string `json:"credit"`
	// URL and DarkURL are the previews, in the admin API.
	URL     string `json:"url"`
	DarkURL string `json:"dark_url"`
}

// choiceOf is what the rule reads of a talkgroup, as the gate reads it
// of a public one: its effective LED colour is its own, its tag's, its
// groups', its system's (ADR 0006).
func (a *Admin) choiceOf(ctx context.Context, sys int64, tg int32) (artwork.Choice, Talkgroup, error) {
	t, err := a.talkgroup(ctx, sys, tg)
	if err != nil {
		return artwork.Choice{}, Talkgroup{}, err
	}
	groups, err := a.st.ListGroups(ctx)
	if err != nil {
		return artwork.Choice{}, t, dbErr("groups", err)
	}
	byName := map[string]db.Group{}
	for _, g := range groups {
		byName[g.Name] = g
	}
	leds := []*string{t.LEDColour}
	if t.Tag != nil {
		tags, err := a.st.ListTags(ctx)
		if err != nil {
			return artwork.Choice{}, t, dbErr("tags", err)
		}
		for _, x := range tags {
			if x.Name == *t.Tag {
				leds = append(leds, x.LedColour)
			}
		}
	}
	var arts []artwork.Group
	for _, n := range t.Groups {
		g := byName[n]
		leds = append(leds, g.LedColour)
		led := ""
		if g.LedColour != nil && *g.LedColour != store.NoSetting {
			led = *g.LedColour
		}
		arts = append(arts, artwork.Group{Name: n, Artwork: g.Artwork, LEDColour: led})
	}
	s, err := a.st.GetSystem(ctx, sys)
	if err != nil {
		return artwork.Choice{}, t, dbErr("system", err)
	}
	leds = append(leds, s.LedColour)
	led := ""
	for _, l := range leds {
		if l != nil {
			if *l != store.NoSetting {
				led = *l
			}
			break
		}
	}
	rm, err := a.st.GetRegionMap(ctx)
	if err != nil {
		return artwork.Choice{}, t, dbErr("region map", err)
	}
	name := t.Name
	if name == "" {
		name = t.Label
	}
	if name == "" {
		name = strconv.Itoa(int(t.ID))
	}
	return artwork.Choice{Name: name, Artwork: t.Artwork, Region: t.Region, Groups: arts, LEDColour: led,
		RegionVersion: rm.Version, Credit: rm.Credit}, t, nil
}

func fromWords(p artwork.Picture) string {
	switch p.Kind {
	case artwork.Own:
		return "Its own picture."
	case artwork.MapOf:
		return "The map of its region, " + p.Region + "."
	case artwork.Logo:
		return "Its group's picture: " + p.Alt + "."
	}
	return "A tile of its group's initials, " + p.Initials + ": it has no picture, region or group picture."
}

func (a *Admin) talkgroupPicture(r *http.Request, _ string) (int, any, error) {
	sys, tg, err := talkgroupPath(r)
	if err != nil {
		return 0, nil, err
	}
	c, _, err := a.choiceOf(r.Context(), sys, tg)
	if err != nil {
		return 0, nil, err
	}
	p := artwork.Choose(c)
	base := fmt.Sprintf("%s/systems/%d/talkgroups/%d/picture/", AdminPath, sys, tg)
	out := Picture{Kind: string(p.Kind), From: fromWords(p), Alt: p.Alt, URL: base + "light", DarkURL: base + "dark"}
	if p.Credit != "" {
		c := p.Credit
		out.Credit = &c
	}
	return http.StatusOK, out, nil
}

// talkgroupPictureImage is the picture's preview in a theme, for any
// talkgroup.
func (a *Admin) talkgroupPictureImage(w http.ResponseWriter, r *http.Request, _ string) {
	th, ok := artwork.ParseTheme(r.PathValue("theme"))
	sys, tg, err := talkgroupPath(r)
	if !ok || err != nil {
		writeJSON(w, http.StatusNotFound, adminError{Code: "picture_not_found", Message: "No such picture."})
		return
	}
	c, _, err := a.choiceOf(r.Context(), sys, tg)
	var v *adminRefusal
	if errors.As(err, &v) {
		writeJSON(w, v.status, v.body)
		return
	}
	if err != nil {
		a.imageFailed(w, err)
		return
	}
	ct, b, err := a.art.Bytes(r.Context(), artwork.Choose(c), th)
	if err != nil {
		a.imageFailed(w, err)
		return
	}
	writeImage(w, r, ct, b)
}

// Regions (ADR 0061).

// RegionsState is GET /api/v1/admin/regions: the regions, how many
// talkgroups name each, the data's credit, and the regions' version.
type RegionsState struct {
	Credit    string       `json:"credit"`
	Version   string       `json:"version"`
	UpdatedAt *time.Time   `json:"updated_at"`
	Regions   []RegionInfo `json:"regions"`
}

// RegionInfo is a region and how many talkgroups name it.
type RegionInfo struct {
	Name       string `json:"name"`
	Talkgroups int64  `json:"talkgroups"`
	// URL and DarkURL are its map's previews, in the admin API.
	URL     string `json:"url"`
	DarkURL string `json:"dark_url"`
}

func regionMapURL(name, theme string) string {
	return AdminPath + "/regions/" + url.PathEscape(name) + "/map/" + theme
}

func (a *Admin) getRegions(r *http.Request, _ string) (int, any, error) {
	ctx := r.Context()
	m, err := a.st.GetRegionMap(ctx)
	if err != nil {
		return 0, nil, dbErr("region map", err)
	}
	rows, err := a.st.RegionTalkgroups(ctx)
	if err != nil {
		return 0, nil, dbErr("regions", err)
	}
	out := RegionsState{Credit: m.Credit, Version: m.Version, Regions: make([]RegionInfo, 0, len(rows))}
	if m.Version != "" {
		out.UpdatedAt = ts(m.UpdatedAt)
	}
	for _, x := range rows {
		out.Regions = append(out.Regions, RegionInfo{Name: x.Name, Talkgroups: x.Talkgroups,
			URL: regionMapURL(x.Name, "light"), DarkURL: regionMapURL(x.Name, "dark")})
	}
	return http.StatusOK, out, nil
}

// regionsAudit is the regions as the audit log records them.
type regionsAudit struct {
	Regions []string `json:"regions"`
	Credit  string   `json:"credit"`
	Version string   `json:"version"`
}

func regionsNow(ctx context.Context, q *db.Queries) (regionsAudit, error) {
	m, err := q.GetRegionMap(ctx)
	if err != nil {
		return regionsAudit{}, dbErr("region map", err)
	}
	rows, err := q.RegionTalkgroups(ctx)
	if err != nil {
		return regionsAudit{}, dbErr("regions", err)
	}
	out := regionsAudit{Regions: make([]string, 0, len(rows)), Credit: m.Credit, Version: m.Version}
	for _, x := range rows {
		out.Regions = append(out.Regions, x.Name)
	}
	return out, nil
}

// RegionsUpload is PUT /api/v1/admin/regions's answer.
type RegionsUpload struct {
	// NameProperty is the property the regions were named by;
	// Properties every property the features have.
	NameProperty string   `json:"name_property"`
	Properties   []string `json:"properties"`
	Regions      []string `json:"regions"`
	// Skipped features had no polygon or no name.
	Skipped int `json:"skipped"`
	// Removed are regions the file left out; TalkgroupsCleared how many
	// talkgroups named them, and now name none.
	Removed           []string `json:"removed"`
	TalkgroupsCleared int64    `json:"talkgroups_cleared"`
}

// putRegions takes a GeoJSON FeatureCollection as the regions, in place
// of those there were, named by ?name_property= (else the property that
// names every feature differently). Talkgroups keep regions still there.
func (a *Admin) putRegions(r *http.Request, who string) (int, any, error) {
	release, err := oneUpload(r.Context())
	if err != nil {
		return 0, nil, err
	}
	defer release()
	prop := r.URL.Query().Get("name_property")
	if len(prop) > 200 {
		return 0, nil, refuseAdmin(http.StatusBadRequest, "invalid_name_property", "name_property is at most 200 characters.")
	}
	rf, err := artwork.ReadRegions(r.Body, prop)
	if err != nil {
		return 0, nil, refuseAdmin(http.StatusBadRequest, "invalid_regions", "%s.", err)
	}
	out, err := a.replaceRegions(r, rf.Regions, nil)
	if err != nil {
		return 0, nil, err
	}
	out.NameProperty, out.Properties, out.Skipped = rf.NameProperty, rf.Properties, rf.Skipped
	a.log.Info("admin uploaded the regions", "admin", who, "regions", len(out.Regions), "removed", len(out.Removed))
	return http.StatusOK, out, nil
}

// replaceRegions makes regions the regions, audited, and the credit too
// when it's given.
func (a *Admin) replaceRegions(r *http.Request, regions []artwork.Region, credit *string) (RegionsUpload, error) {
	ctx := r.Context()
	names := make([]string, 0, len(regions))
	for _, x := range regions {
		names = append(names, x.Name)
	}
	out := RegionsUpload{Regions: names, Removed: []string{}}
	err := a.audited(r, func(q *db.Queries, au *store.Audit) error {
		if err := au.Lock(store.AuditRegions, store.AuditRegions); err != nil {
			return dbErr("regions", err)
		}
		before, err := regionsNow(ctx, q)
		if err != nil {
			return err
		}
		for _, n := range before.Regions {
			if !containsString(names, n) {
				out.Removed = append(out.Removed, n)
			}
		}
		if out.TalkgroupsCleared, err = q.TalkgroupsLosingRegion(ctx, names); err != nil {
			return dbErr("regions", err)
		}
		for _, x := range regions {
			if err := q.PutRegion(ctx, db.PutRegionParams{Name: x.Name, Geometry: x.GeometryJSON()}); err != nil {
				return dbErr("region", err)
			}
		}
		if _, err := q.DeleteRegionsNotIn(ctx, names); err != nil {
			return dbErr("regions", err)
		}
		c := before.Credit
		if credit != nil {
			c = *credit
		}
		if err := q.SetRegionMap(ctx, db.SetRegionMapParams{Credit: c, Version: artwork.Version(regions)}); err != nil {
			return dbErr("region map", err)
		}
		after, err := regionsNow(ctx, q)
		if err != nil {
			return err
		}
		return au.Record(store.Change{Kind: store.AuditRegions, Thing: store.AuditRegions, Label: "Regions",
			Before: before, After: after})
	})
	return out, err
}

func containsString(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// regionsFields are PATCH /api/v1/admin/regions's: the data's credit,
// shown where a map is (R121), such as "Map data © State of Example,
// CC BY 4.0".
type regionsFields struct {
	Credit *string `json:"credit"`
}

func (a *Admin) patchRegions(r *http.Request, who string) (int, any, error) {
	var in regionsFields
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	if in.Credit == nil {
		return 0, nil, refuseAdmin(http.StatusBadRequest, "credit_required", "Give the credit, or \"\" for none.")
	}
	if err := text("credit", *in.Credit, 0, artwork.MaxCredit); err != nil {
		return 0, nil, err
	}
	ctx := r.Context()
	err := a.audited(r, func(q *db.Queries, au *store.Audit) error {
		if err := au.Lock(store.AuditRegions, store.AuditRegions); err != nil {
			return dbErr("regions", err)
		}
		before, err := regionsNow(ctx, q)
		if err != nil {
			return err
		}
		if err := q.SetRegionMap(ctx, db.SetRegionMapParams{Credit: *in.Credit, Version: before.Version}); err != nil {
			return dbErr("region map", err)
		}
		after := before
		after.Credit = *in.Credit
		return au.Record(store.Change{Kind: store.AuditRegions, Thing: store.AuditRegions, Label: "Regions",
			Before: before, After: after})
	})
	if err != nil {
		return 0, nil, err
	}
	a.log.Info("admin changed the regions' credit", "admin", who)
	return a.getRegions(r, who)
}

// deleteRegions removes every region; their talkgroups name none.
func (a *Admin) deleteRegions(r *http.Request, who string) (int, any, error) {
	out, err := a.replaceRegions(r, nil, nil)
	if err != nil {
		return 0, nil, err
	}
	a.log.Info("admin removed the regions", "admin", who, "removed", len(out.Removed))
	return http.StatusOK, out, nil
}

// regionMapImage is a region's map, in a theme.
func (a *Admin) regionMapImage(w http.ResponseWriter, r *http.Request, _ string) {
	th, ok := artwork.ParseTheme(r.PathValue("theme"))
	name := r.PathValue("region")
	notFound := func() {
		writeJSON(w, http.StatusNotFound, adminError{Code: "region_not_found", Message: "No region has that name."})
	}
	if !ok {
		notFound()
		return
	}
	m, err := a.st.GetRegionMap(r.Context())
	if err != nil {
		a.imageFailed(w, err)
		return
	}
	ct, b, err := a.art.Bytes(r.Context(), artwork.Picture{Kind: artwork.MapOf, Region: name, RegionVersion: m.Version}, th)
	if errors.Is(err, artwork.ErrNoRegion) {
		notFound()
		return
	}
	if err != nil {
		a.imageFailed(w, err)
		return
	}
	writeImage(w, r, ct, b)
}

// RegionSuggestion is a region suggested for a talkgroup that names none,
// from its label or name (R122), for the admin to confirm.
type RegionSuggestion struct {
	SystemID    int64  `json:"system_id"`
	TalkgroupID int32  `json:"talkgroup_id"`
	Label       string `json:"label"`
	Name        string `json:"name"`
	State       string `json:"state"`
	Region      string `json:"region"`
	// Why is the part of its label or name that matched.
	Why string `json:"why"`
}

func (a *Admin) regionSuggestions(r *http.Request, _ string) (int, any, error) {
	ctx := r.Context()
	regions, err := a.st.RegionTalkgroups(ctx)
	if err != nil {
		return 0, nil, dbErr("regions", err)
	}
	names := make([]string, 0, len(regions))
	for _, x := range regions {
		names = append(names, x.Name)
	}
	tgs, err := a.st.ExportTalkgroups(ctx)
	if err != nil {
		return 0, nil, dbErr("talkgroups", err)
	}
	type key struct {
		s int64
		t int32
	}
	by := map[key]db.ExportTalkgroupsRow{}
	var named []artwork.Named
	// Every talkgroup: those that name a region teach its family their
	// groups (ADR 0065); the rest are the ones suggested for.
	for _, t := range tgs {
		n := artwork.Named{System: t.SystemID, ID: t.TalkgroupID, Label: t.Label, Name: t.Name, Groups: t.Groups}
		if t.Region != nil {
			n.Region = *t.Region
		} else {
			by[key{t.SystemID, t.TalkgroupID}] = t
		}
		named = append(named, n)
	}
	out := []RegionSuggestion{}
	if len(names) == 0 {
		return http.StatusOK, out, nil
	}
	for _, s := range artwork.Suggest(names, named) {
		t := by[key{s.System, s.ID}]
		out = append(out, RegionSuggestion{SystemID: s.System, TalkgroupID: s.ID, Label: t.Label, Name: t.Name,
			State: string(t.State), Region: s.Region, Why: s.Why})
	}
	return http.StatusOK, out, nil
}
