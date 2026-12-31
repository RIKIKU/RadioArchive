// Package features hides a feature that's being tried out until an admin
// opens it (SPEC.md R143-R143f; ADR 0082): one "Who can see this?" setting
// for each, on the Features page in Admin, in the shape PagerArchive has
// (its own copy: the two apps share nothing at runtime). docs/features.md
// says how to put a new feature behind it.
//
// A feature is declared here, in Declared, and nowhere else: a key, its
// name, a line on what it is, and who sees it at first. The database holds
// only what an admin chose since. When a feature is open for good, its
// declaration and checks come out, and what's left of it in the database is
// deleted when the API next starts (Gate.Prune).
package features

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/RIKIKU/RadioArchive/internal/store"
	"github.com/RIKIKU/RadioArchive/internal/store/db"
)

// Access is who can see a feature.
type Access string

const (
	// Off: nobody, admins included.
	Off Access = "off"
	// Admins: admins only.
	Admins Access = "admins"
	// Testers: admins, and the accounts chosen for this feature.
	Testers Access = "testers"
	// Everyone: every listener, signed in or not, as the radio is public
	// (P3).
	Everyone Access = "everyone"
)

// Accesses lists them, in the order the page shows them.
var Accesses = []Access{Off, Admins, Testers, Everyone}

// Valid reports whether a is one of them.
func (a Access) Valid() bool { return slices.Contains(Accesses, a) }

// Feature is a feature being tried out, as declared.
type Feature struct {
	// Key names it in the code, the database and the API; it never changes.
	Key string
	// Name and Description are what the Features page says of it.
	Name        string
	Description string
	// Start is who sees it until an admin chooses.
	Start Access
}

// The keys of the features being tried out.
const (
	// Speaker is Play on a speaker (R138-R142; ADR 0081): the listening
	// set as one stream, and the Listen page's button for it.
	Speaker = "speaker"
)

// Declared lists every feature being tried out. A feature is added here, and
// taken out when it's open for good.
var Declared = []Feature{
	{Key: Speaker, Name: "Play on a speaker",
		Description: "The listening set as one stream, for a network speaker or a media player.", Start: Testers},
}

// Who is the listener asking: their account, and whether it's an admin
// now (its role admin and its status active, read with the session). The
// zero Who is someone signed out.
type Who struct {
	Issuer, Subject string
	Admin           bool
}

// readTimeout bounds each read of a setting, so a database that's unwell
// makes a feature Off at once rather than holding up the request that
// asked.
const readTimeout = 2 * time.Second

// Gate says who can see each feature. A nil *Gate, or one with no Store,
// has every feature Off.
type Gate struct {
	Store *store.Store
	Log   *slog.Logger
	// Issuer is the deployment's sign-in issuer, whose accounts are chosen
	// as testers; "" with sign-in off, when nobody is.
	Issuer string
	// Links signs and checks a speaker's links (links.go); nil with
	// sign-in off, when none is given.
	Links *Links
	// Declared, for tests: the features in place of the package's.
	Declared []Feature
}

func (g *Gate) declared() []Feature {
	if g.Declared != nil {
		return g.Declared
	}
	return Declared
}

// Find is a declared feature.
func (g *Gate) Find(key string) (Feature, bool) {
	if g == nil {
		return Feature{}, false
	}
	for _, f := range g.declared() {
		if f.Key == key {
			return f, true
		}
	}
	return Feature{}, false
}

func (g *Gate) log() *slog.Logger {
	if g.Log == nil {
		return slog.Default()
	}
	return g.Log
}

// Access is who can see a feature now, read afresh each time, so a change
// works straight away. It never fails: a feature that isn't declared, or
// whose setting can't be read, is Off, and nothing else suffers.
func (g *Gate) Access(ctx context.Context, key string) Access {
	if g == nil || g.Store == nil {
		return Off
	}
	f, ok := g.Find(key)
	if !ok {
		return Off
	}
	rctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	v, err := g.Store.FeatureAccess(rctx, key)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return f.Start
	case err != nil:
		if ctx.Err() == nil {
			g.log().Error("a feature's setting can't be read, so it's off", "feature", key, "error", store.SafeError(err))
		}
		return Off
	}
	if a := Access(v); a.Valid() {
		return a
	}
	return Off
}

// Open reports whether a feature is open to who now.
func (g *Gate) Open(ctx context.Context, key string, who Who) bool {
	return g.OpenAt(ctx, key, g.Access(ctx, key), who)
}

// OpenAt is Open for an access already read.
func (g *Gate) OpenAt(ctx context.Context, key string, a Access, who Who) bool {
	switch a {
	case Everyone:
		return true
	case Admins:
		return who.Subject != "" && who.Admin
	case Testers:
		if who.Subject == "" {
			return false
		}
		if who.Admin {
			return true
		}
		return g.tester(ctx, key, who.Issuer, who.Subject)
	}
	return false
}

// tester says whether an account is one of a feature's testers; false if
// that can't be read.
func (g *Gate) tester(ctx context.Context, key, issuer, subject string) bool {
	if g.Issuer == "" || issuer != g.Issuer {
		return false
	}
	rctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	ok, err := g.Store.IsFeatureTester(rctx, db.IsFeatureTesterParams{Feature: key, Issuer: issuer, Subject: subject})
	if err != nil {
		if ctx.Err() == nil {
			g.log().Error("a feature's testers can't be read, so it's off for them", "feature", key, "error", store.SafeError(err))
		}
		return false
	}
	return ok
}

// openAccount is OpenAt for an account named by its subject alone, as a
// speaker's link names it: its role and status are read now, so an admin
// made a listener, or an account disabled or deleted, has nothing.
func (g *Gate) openAccount(ctx context.Context, key string, a Access, subject string) bool {
	if a == Everyone {
		return true
	}
	if a == Off || g.Issuer == "" || subject == "" {
		return false
	}
	rctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	acc, err := g.Store.Account(rctx, g.Issuer, subject)
	if err != nil {
		if ctx.Err() == nil {
			g.log().Error("an account can't be read, so a feature is off for it", "feature", key, "error", err.Error())
		}
		return false
	}
	if acc == nil || acc.Status != store.StatusActive {
		return false
	}
	return g.OpenAt(ctx, key, a, Who{Issuer: acc.Issuer, Subject: acc.Subject, Admin: acc.Admin()})
}

// OpenTo lists the features open to who, for the web app to follow.
func (g *Gate) OpenTo(ctx context.Context, who Who) []string {
	out := []string{}
	if g == nil {
		return out
	}
	for _, f := range g.declared() {
		if g.Open(ctx, f.Key, who) {
			out = append(out, f.Key)
		}
	}
	return out
}

// Tester is an account chosen to try a feature: its subject, and its name
// now (else its email).
type Tester struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// State is a feature as the Features page shows it.
type State struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Access      Access   `json:"access"`
	Testers     []Tester `json:"testers"`
}

// List is every declared feature, with who can see it and its testers.
// Unlike Access, it fails when the settings can't be read: the page says so
// rather than show a choice that may not be so.
func (g *Gate) List(ctx context.Context) ([]State, error) {
	rows, err := g.Store.FeatureAccesses(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the features: %s", store.SafeError(err))
	}
	chosen := map[string]Access{}
	for _, r := range rows {
		chosen[r.Feature] = Access(r.Access)
	}
	var testers []db.FeatureTestersRow
	if g.Issuer != "" {
		if testers, err = g.Store.FeatureTesters(ctx, g.Issuer); err != nil {
			return nil, fmt.Errorf("read the features' testers: %s", store.SafeError(err))
		}
	}
	out := []State{}
	for _, f := range g.declared() {
		s := State{Key: f.Key, Name: f.Name, Description: f.Description, Access: f.Start, Testers: []Tester{}}
		if a, ok := chosen[f.Key]; ok {
			s.Access = a
			if !a.Valid() {
				s.Access = Off
			}
		}
		for _, t := range testers {
			if t.Feature == f.Key {
				name := t.Name
				if name == "" {
					name = t.Email
				}
				s.Testers = append(s.Testers, Tester{ID: t.Subject, Name: name})
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// Errors a change can have.
var (
	ErrNoFeature = errors.New("features: no such feature")
	ErrAccess    = fmt.Errorf("features: who can see it is one of %q, %q, %q or %q", Off, Admins, Testers, Everyone)
	ErrNoAccount = errors.New("features: only an active account can be chosen")
)

// accessField and testerField are what a feature's audit entries record
// (store.AuditFeature): who could see it, and a tester chosen or taken off
// by their account's subject alone, named when the log is read (ADR 0080).
type accessField struct {
	Access Access `json:"access"`
}

type testerField struct {
	Tester *string `json:"tester"`
}

// Set changes who can see a feature, at once, as by, in the audit log. It
// returns what it was.
func (g *Gate) Set(ctx context.Context, by store.Actor, key string, a Access) (Access, error) {
	f, ok := g.Find(key)
	if !ok {
		return "", ErrNoFeature
	}
	if !a.Valid() {
		return "", ErrAccess
	}
	var from Access
	err := g.Store.Audited(ctx, by, func(q *db.Queries, au *store.Audit) error {
		if err := q.EnsureFeatureAccess(ctx, db.EnsureFeatureAccessParams{Feature: key, Start: string(f.Start)}); err != nil {
			return err
		}
		was, err := q.LockFeatureAccess(ctx, key)
		if err != nil {
			return err
		}
		from = Access(was)
		if err := q.SetFeatureAccess(ctx, db.SetFeatureAccessParams{Feature: key, Access: string(a)}); err != nil {
			return err
		}
		return au.Record(store.Change{Kind: store.AuditFeature, Thing: key, Label: f.Name,
			Before: accessField{from}, After: accessField{a}})
	})
	if err != nil {
		return "", g.failed("change who can see a feature", err)
	}
	return from, nil
}

// AddTester chooses an active account to try a feature, as by, in the audit
// log. It reports whether it wasn't chosen already.
func (g *Gate) AddTester(ctx context.Context, by store.Actor, key, subject string) (bool, error) {
	f, ok := g.Find(key)
	if !ok {
		return false, ErrNoFeature
	}
	if g.Issuer == "" || subject == "" {
		return false, ErrNoAccount
	}
	var added bool
	err := g.Store.Audited(ctx, by, func(q *db.Queries, au *store.Audit) error {
		if err := au.Lock(store.AuditFeature, key); err != nil {
			return err
		}
		already, err := q.IsFeatureTester(ctx, db.IsFeatureTesterParams{Feature: key, Issuer: g.Issuer, Subject: subject})
		if err != nil || already {
			return err
		}
		n, err := q.AddFeatureTester(ctx, db.AddFeatureTesterParams{Feature: key, Issuer: g.Issuer, Subject: subject})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNoAccount
		}
		added = true
		return au.Record(store.Change{Kind: store.AuditFeature, Thing: key, Label: f.Name,
			Before: testerField{}, After: testerField{&subject}})
	})
	if err != nil {
		return false, g.failed("choose a tester", err)
	}
	return added, nil
}

// RemoveTester takes an account off a feature's testers, as by, in the
// audit log. It reports whether it was one of them.
func (g *Gate) RemoveTester(ctx context.Context, by store.Actor, key, subject string) (bool, error) {
	f, ok := g.Find(key)
	if !ok {
		return false, ErrNoFeature
	}
	if g.Issuer == "" {
		return false, nil
	}
	var removed bool
	err := g.Store.Audited(ctx, by, func(q *db.Queries, au *store.Audit) error {
		if err := au.Lock(store.AuditFeature, key); err != nil {
			return err
		}
		n, err := q.RemoveFeatureTester(ctx, db.RemoveFeatureTesterParams{Feature: key, Issuer: g.Issuer, Subject: subject})
		if err != nil || n == 0 {
			return err
		}
		removed = true
		return au.Record(store.Change{Kind: store.AuditFeature, Thing: key, Label: f.Name,
			Before: testerField{&subject}, After: testerField{}})
	})
	if err != nil {
		return false, g.failed("take a tester off", err)
	}
	return removed, nil
}

// failed keeps the refusals callers tell apart, and reduces anything else
// to what may be logged.
func (g *Gate) failed(what string, err error) error {
	if errors.Is(err, ErrNoAccount) || errors.Is(err, store.ErrNoActor) {
		return err
	}
	return fmt.Errorf("%s: %s", what, store.SafeError(err))
}

// Prune deletes what's left of features no longer declared, with a line in
// the log. The API does it as it starts.
func (g *Gate) Prune(ctx context.Context) error {
	keys := []string{}
	for _, f := range g.declared() {
		keys = append(keys, f.Key)
	}
	settings, err := g.Store.PruneFeatureAccess(ctx, keys)
	if err != nil {
		return fmt.Errorf("remove the settings of features no longer declared: %s", store.SafeError(err))
	}
	testers, err := g.Store.PruneFeatureTesters(ctx, keys)
	if err != nil {
		return fmt.Errorf("remove the testers of features no longer declared: %s", store.SafeError(err))
	}
	if settings+testers > 0 {
		g.log().Info("the settings of features no longer being tried out were removed", "settings", settings, "testers", testers)
	}
	return nil
}
