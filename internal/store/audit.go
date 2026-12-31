package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RIKIKU/RadioArchive/internal/store/db"
)

// The audit log (SPEC.md R12, R54; ADR 0029): every admin change, written
// by Audited in the same transaction as the change, so a change can't
// commit without its entry and an entry can't exist without its change. It
// holds the names of the admins who made changes, because admins read it;
// nothing here logs. It never holds the name or email of an account an
// entry is about: AuditEntries names it as it is when read, or DeletedUser
// (security review, 2026-12-14; ADR 0080).

// How an admin change was made: from how the request was signed in, never
// from what the client says.
const (
	// ViaBrowser: a browser's session cookie.
	ViaBrowser = "browser"
	// ViaModule: the PowerShell module's bearer token (issue #116).
	ViaModule = "module"
	// ViaImport: the setup import (issue #115).
	ViaImport = "import"
	// ViaNightly: the nightly run's prune of the audit log itself (ADR
	// 0032), by SystemSubject. Only the database's prune writes it;
	// Audited refuses it.
	ViaNightly = "nightly"
)

// SystemSubject is who the nightly prune's entry names: no account.
const SystemSubject = "system"

// The kinds of thing an admin changes.
const (
	AuditSystem    = "system"
	AuditTalkgroup = "talkgroup"
	AuditUnit      = "unit"
	AuditGroup     = "group"
	AuditTag       = "tag"
	// AuditRegions is the regions' upload and credit (ADR 0061): one
	// thing, "regions".
	AuditRegions    = "regions"
	AuditAttachment = "attachment"
	AuditRecorder   = "recorder"
	AuditRetention  = "retention"
	AuditAccount    = "account"
	// AuditAliasRequest is an alias request's review (ADR 0077): its
	// approval or rejection, by the request's ID.
	AuditAliasRequest = "alias_request"
	// AuditAudit is the audit log itself: the nightly prune's entry
	// (ADR 0032).
	AuditAudit = "audit"
	// AuditFeature is a feature being tried out (ADR 0082), by its key:
	// who can see it ("access"), and each tester chosen or taken off
	// ("tester", the account's subject, named when read).
	AuditFeature = "feature"
)

// DeletedUser is the label of an account entry whose account has been
// deleted, and the deletion's own entry's (ADR 0080), as alias requests
// name a deleted account (ADR 0077).
const DeletedUser = "deleted user"

// AuditKinds are the kinds, in the order the Audit log page lists them.
var AuditKinds = []string{AuditSystem, AuditTalkgroup, AuditUnit, AuditAliasRequest, AuditGroup, AuditTag, AuditRegions, AuditAttachment,
	AuditRecorder, AuditRetention, AuditAccount, AuditFeature, AuditAudit}

// AuditRetentionThing is the audit log's own retention setting's thing,
// beside the recordings' (""), both of kind retention.
const AuditRetentionThing = "audit"

// What an entry says happened to its thing.
const (
	Created = "created"
	Changed = "changed"
	Deleted = "deleted"
)

// Actor is the admin making a change, and how: who and how in each entry.
type Actor struct {
	// Issuer and Subject are the admin's account.
	Issuer, Subject string
	// Name and Email are as they were at the change.
	Name, Email string
	// Via is ViaBrowser, ViaModule or ViaImport.
	Via string
}

// ErrNoActor: an admin change without an admin, or without how it was
// made. Nothing is changed.
var ErrNoActor = errors.New("store: an audited change needs its admin and how it was made")

func (a Actor) check() error {
	if a.Subject == "" || (a.Via != ViaBrowser && a.Via != ViaModule && a.Via != ViaImport) {
		return ErrNoActor
	}
	return nil
}

// Change is one thing's change, as Audit.Record takes it. Before and After
// are the thing as the admin API shows it (a struct that marshals to a JSON
// object, without its timestamps): Before nil is a creation, After nil a
// deletion.
type Change struct {
	Kind string
	// Thing is which one, a stable key: "1" (system 1), "1/1001" (its
	// talkgroup 1001), "1/5100-5199" (a range of its units), a group's or
	// tag's ID, "Bench/ex" (an attachment), a recorder's name, the
	// account's subject; "" for retention.
	Thing string
	// Label is the name the thing goes by, for people: "EX 1001 DISP N".
	// An account's entry has none, or DeletedUser for its deletion: it's
	// named when read (ADR 0080).
	Label         string
	Before, After any
}

// FieldChange is one field's change: null before for a field a creation
// set, null after for one a deletion took.
type FieldChange struct {
	Field  string          `json:"field"`
	Before json.RawMessage `json:"before"`
	After  json.RawMessage `json:"after"`
}

// Audit records the changes of one audited transaction.
type Audit struct {
	ctx context.Context
	q   *db.Queries
	by  Actor
	n   int
	// req is the alias request being approved, which the radio's history
	// entry names (ADR 0077); nil for an admin's own change.
	req *requestRef
}

// requestRef is an approved request and who made it.
type requestRef struct {
	id              int64
	issuer, subject string
}

// Lock waits for any other audited change of the thing to finish, so the
// "before" read after it is the thing as this change finds it. A change
// locks its thing before reading it.
func (au *Audit) Lock(kind, thing string) error {
	return au.q.LockAuditThing(au.ctx, db.LockAuditThingParams{Kind: kind, Thing: thing})
}

// Record writes c's entry, in the transaction. A change that changes no
// field writes nothing: nothing happened.
func (au *Audit) Record(c Change) error {
	action, fields, err := diff(c.Before, c.After)
	if err != nil {
		return err
	}
	if len(fields) == 0 {
		return nil
	}
	b, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if err := au.q.InsertAuditEntry(au.ctx, db.InsertAuditEntryParams{Issuer: au.by.Issuer, Subject: au.by.Subject,
		AdminName: au.by.Name, AdminEmail: au.by.Email, Via: au.by.Via, Kind: c.Kind, Thing: c.Thing,
		Label: c.Label, Action: action, Changes: b}); err != nil {
		return err
	}
	au.n++
	if c.Kind == AuditUnit {
		return au.unitHistory(c, action)
	}
	return nil
}

// unitHistory writes a radio's alias history entry (R135; ADR 0077) for a
// change of its own unit, whoever made it and however: every unit change
// is recorded here, so none is missed and "changed since requested" is
// exact. A range's change has none: requests are about radios. Deleting a
// radio's unit closes its waiting changes and deletions as "unit deleted".
func (au *Audit) unitHistory(c Change, action string) error {
	sys, unit, ok := radioThing(c.Thing)
	if !ok {
		return nil
	}
	aliasOf := func(v any) (*string, error) {
		if v == nil {
			return nil, nil
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		var u struct {
			Alias *string `json:"alias"`
		}
		if err := json.Unmarshal(b, &u); err != nil {
			return nil, err
		}
		return u.Alias, nil
	}
	before, err := aliasOf(c.Before)
	if err != nil {
		return err
	}
	after, err := aliasOf(c.After)
	if err != nil {
		return err
	}
	if action == Changed && before != nil && after != nil && *before == *after {
		return nil // something else changed, never the alias
	}
	p := db.InsertAliasChangeParams{SystemID: sys, Unit: unit, Action: action, AliasBefore: before, AliasAfter: after,
		Via: au.by.Via, AdminIssuer: au.by.Issuer, AdminSubject: au.by.Subject, AdminName: au.by.Name, AdminEmail: au.by.Email}
	if au.req != nil {
		p.RequestID, p.RequesterIssuer, p.RequesterSubject = &au.req.id, &au.req.issuer, &au.req.subject
	}
	if err := au.q.InsertAliasChange(au.ctx, p); err != nil {
		return err
	}
	if action == Deleted {
		return au.q.CloseUnitDeletedAliasRequests(au.ctx, db.CloseUnitDeletedAliasRequestsParams{SystemID: sys, Unit: unit})
	}
	return nil
}

// radioThing reads a radio's unit from its audit thing, "1/5001"; false
// for a range's ("1/5100-5199").
func radioThing(thing string) (sys, unit int64, ok bool) {
	s, u, found := strings.Cut(thing, "/")
	if !found || strings.Contains(u, "-") {
		return 0, 0, false
	}
	sys, err1 := strconv.ParseInt(s, 10, 64)
	unit, err2 := strconv.ParseInt(u, 10, 64)
	return sys, unit, err1 == nil && err2 == nil && unit > 0
}

// Audited runs f in one transaction, as by: f makes an admin change with q
// and records it with au. f's error, or a failure writing an entry, rolls
// back the change and every entry with it. by must name the admin and how
// the change was made, or nothing is run.
func (s *Store) Audited(ctx context.Context, by Actor, f func(q *db.Queries, au *Audit) error) error {
	if err := by.check(); err != nil {
		return err
	}
	return s.inTx(ctx, func(q *db.Queries) error {
		return f(q, &Audit{ctx: ctx, q: q, by: by})
	})
}

// Changes is what changed from before to after, field by field, as Record
// would record it (nil before: every field, a creation). The setup
// import's preview lists the same changes its entries then hold (ADR 0030).
func Changes(before, after any) ([]FieldChange, error) {
	_, out, err := diff(before, after)
	return out, err
}

// field is one JSON object member, in its order.
type field struct {
	name string
	raw  json.RawMessage
}

// fields are v's JSON object members in order; nil for nil or null.
func fields(v any) ([]field, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(b, []byte("null")) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("store: an audited thing must be a JSON object, not %s", b)
	}
	var out []field
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		out = append(out, field{name: t.(string), raw: raw})
	}
	return out, nil
}

var null = json.RawMessage("null")

// diff is what changed from before to after, field by field, in after's
// order (then before's, for fields after lacks).
func diff(before, after any) (string, []FieldChange, error) {
	bf, err := fields(before)
	if err != nil {
		return "", nil, err
	}
	af, err := fields(after)
	if err != nil {
		return "", nil, err
	}
	var out []FieldChange
	switch {
	case bf == nil && af == nil:
		return "", nil, errors.New("store: an audited change needs a before or an after")
	case bf == nil:
		for _, f := range af {
			out = append(out, FieldChange{Field: f.name, Before: null, After: f.raw})
		}
		return Created, out, nil
	case af == nil:
		for _, f := range bf {
			out = append(out, FieldChange{Field: f.name, Before: f.raw, After: null})
		}
		return Deleted, out, nil
	}
	was := map[string]json.RawMessage{}
	for _, f := range bf {
		was[f.name] = f.raw
	}
	seen := map[string]bool{}
	for _, f := range af {
		seen[f.name] = true
		b, ok := was[f.name]
		if !ok {
			b = null
		}
		if !sameJSON(b, f.raw) {
			out = append(out, FieldChange{Field: f.name, Before: b, After: f.raw})
		}
	}
	for _, f := range bf {
		if !seen[f.name] && !sameJSON(f.raw, null) {
			out = append(out, FieldChange{Field: f.name, Before: f.raw, After: null})
		}
	}
	return Changed, out, nil
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y bytes.Buffer
	if json.Compact(&x, a) != nil || json.Compact(&y, b) != nil {
		return bytes.Equal(a, b)
	}
	return bytes.Equal(x.Bytes(), y.Bytes())
}

// AuditEntry is one entry, as the read API shows it.
type AuditEntry struct {
	ID      int64
	At      time.Time
	By      Actor
	Kind    string
	Thing   string
	Label   string
	Action  string
	Changes []FieldChange
}

// AuditFilter narrows the entries; zero values don't.
type AuditFilter struct {
	// Subject is the admin's account.
	Subject     string
	Kind, Thing string
	// Since and Until bound when, Until exclusive.
	Since, Until time.Time
	// AfterAt and AfterID are the cursor: the last entry of the page
	// before. Zero for the first page.
	AfterAt time.Time
	AfterID int64
	// Oldest lists oldest first; the cursor is then the last entry of the
	// page before in that order.
	Oldest bool
	// Limit is the page's size.
	Limit int
}

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optTime(t time.Time) pgtype.Timestamptz {
	if t.IsZero() {
		return pgtype.Timestamptz{}
	}
	return ts(t)
}

// AuditEntries are the entries f selects, newest first (oldest first with
// f.Oldest). It writes nothing: reading the audit log isn't in it.
func (s *Store) AuditEntries(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	p := db.ListAuditEntriesParams{Subject: optString(f.Subject), Kind: optString(f.Kind), Thing: optString(f.Thing),
		Since: optTime(f.Since), Until: optTime(f.Until), PageSize: int32(f.Limit)}
	if !f.AfterAt.IsZero() {
		p.AfterAt, p.AfterID = ts(f.AfterAt), &f.AfterID
	}
	var rows []db.AuditLog
	var err error
	if f.Oldest {
		rows, err = s.ListAuditEntriesOldest(ctx, db.ListAuditEntriesOldestParams(p))
	} else {
		rows, err = s.ListAuditEntries(ctx, p)
	}
	if err != nil {
		return nil, fmt.Errorf("read the audit log: %s", SafeError(err))
	}
	names, err := s.accountNames(ctx, rows)
	if err != nil {
		return nil, err
	}
	out := make([]AuditEntry, 0, len(rows))
	for _, r := range rows {
		e := AuditEntry{ID: r.ID, At: r.At.Time, Kind: r.Kind, Thing: r.Thing, Label: r.Label, Action: r.Action,
			By: Actor{Issuer: r.Issuer, Subject: r.Subject, Name: r.AdminName, Email: r.AdminEmail, Via: r.Via}}
		if r.Kind == AuditAccount {
			e.Label = DeletedUser
			if n, ok := names[accountKey{r.Issuer, r.Thing}]; ok {
				e.Label = n
			}
		}
		if err := json.Unmarshal(r.Changes, &e.Changes); err != nil {
			return nil, fmt.Errorf("read the audit log: entry %d: %T", r.ID, err)
		}
		if r.Kind == AuditFeature {
			nameTesters(e.Changes, r.Issuer, names)
		}
		out = append(out, e)
	}
	return out, nil
}

// accountKey is an account, by issuer and subject.
type accountKey struct{ issuer, subject string }

// accountNames names the accounts the account entries among rows are about
// (an entry's issuer is the admin's, whose accounts they change), as they
// are now: the name, or the email if it has none. An account deleted since
// isn't there (ADR 0080).
func (s *Store) accountNames(ctx context.Context, rows []db.AuditLog) (map[accountKey]string, error) {
	var p db.AuditAccountNamesParams
	for _, r := range rows {
		if r.Kind == AuditAccount {
			p.Issuers, p.Subjects = append(p.Issuers, r.Issuer), append(p.Subjects, r.Thing)
		}
		if r.Kind == AuditFeature {
			for _, s := range testerSubjects(r.Changes) {
				p.Issuers, p.Subjects = append(p.Issuers, r.Issuer), append(p.Subjects, s)
			}
		}
	}
	if len(p.Subjects) == 0 {
		return nil, nil
	}
	as, err := s.AuditAccountNames(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("read the audit log: %s", SafeError(err))
	}
	out := make(map[accountKey]string, len(as))
	for _, a := range as {
		n := a.Name
		if n == "" {
			n = a.Email
		}
		out[accountKey{a.Issuer, a.Subject}] = n
	}
	return out, nil
}

// TesterField is a feature entry's field for a tester chosen (after) or
// taken off (before): the account's subject, which is all the entry holds
// of them; AuditEntries names it as it is when read (ADR 0080, ADR 0082).
const TesterField = "tester"

// testerSubjects are the accounts a feature entry's tester field names.
func testerSubjects(raw []byte) []string {
	var cs []FieldChange
	if json.Unmarshal(raw, &cs) != nil {
		return nil
	}
	var out []string
	for _, c := range cs {
		if c.Field != TesterField {
			continue
		}
		for _, v := range []json.RawMessage{c.Before, c.After} {
			var s string
			if json.Unmarshal(v, &s) == nil && s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// nameTesters puts each tester's name now in place of their subject, or
// DeletedUser once the account is gone.
func nameTesters(cs []FieldChange, issuer string, names map[accountKey]string) {
	for i, c := range cs {
		if c.Field != TesterField {
			continue
		}
		for _, v := range []*json.RawMessage{&cs[i].Before, &cs[i].After} {
			var s string
			if json.Unmarshal(*v, &s) != nil || s == "" {
				continue
			}
			n, ok := names[accountKey{issuer, s}]
			if !ok {
				n = DeletedUser
			}
			*v, _ = json.Marshal(n)
		}
	}
}

// AuditAdmin is someone with an entry: their account's subject, with the
// name and email of their latest entry. The system's prune is one.
type AuditAdmin struct {
	Subject, Name, Email string
}

// AuditAdmins is everyone with an entry, for the Audit log page's "who"
// filter. It writes nothing.
func (s *Store) AuditAdmins(ctx context.Context) ([]AuditAdmin, error) {
	rows, err := s.ListAuditAdmins(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the audit log: %s", SafeError(err))
	}
	out := make([]AuditAdmin, 0, len(rows))
	for _, r := range rows {
		out = append(out, AuditAdmin{Subject: r.Subject, Name: r.AdminName, Email: r.AdminEmail})
	}
	return out, nil
}

// AuditPrune is what one prune of the audit log did (ADR 0032).
type AuditPrune struct {
	// Deleted is how many entries went: those from before Cutoff, the
	// database's now less Days.
	Deleted int64
	Cutoff  time.Time
	Days    int
}

// PruneAuditLog deletes the entries past the audit log's retention period
// and, when any went, writes one entry saying how many and from before
// when, as the system (ViaNightly). It's the nightly run's; nothing else
// can delete an entry (migration 00026).
func (s *Store) PruneAuditLog(ctx context.Context) (AuditPrune, error) {
	r, err := s.Queries.PruneAuditLog(ctx)
	if err != nil {
		return AuditPrune{}, fmt.Errorf("prune the audit log: %s", SafeError(err))
	}
	return AuditPrune{Deleted: r.Deleted, Cutoff: r.Cutoff.Time, Days: int(r.Days)}, nil
}
