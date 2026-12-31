package features

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/store"
	"github.com/RIKIKU/RadioArchive/internal/store/storetest"
)

const issuer = "https://auth.example.test/application/o/radioarchive/"

var by = store.Actor{Issuer: issuer, Subject: "admin-1", Name: "Made Up Admin", Email: "admin@example.test", Via: store.ViaBrowser}

// gateEnv is a database of the test's own, with an admin, two listeners
// and a gate over two made-up features.
func gateEnv(t *testing.T) (*Gate, *store.Store, *bytes.Buffer) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, storetest.FreshURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	for _, a := range []struct{ subject, name, email string }{
		{"admin-1", "Made Up Admin", "admin@example.test"},
		{"listener-2", "Made Up Two", "two@example.test"},
		{"listener-3", "", "three@example.test"},
	} {
		if _, _, err := st.SignInAccount(ctx, store.SignIn{Issuer: issuer, Subject: a.subject, Name: a.name, Email: a.email,
			EmailVerified: true, InitialAdmin: "admin@example.test", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	logs := &bytes.Buffer{}
	links, _ := NewLinks([]byte(secret), nil)
	g := &Gate{Store: st, Log: slog.New(slog.NewJSONHandler(logs, nil)), Issuer: issuer, Links: links,
		Declared: []Feature{
			{Key: "speaker", Name: "Play on a speaker", Description: "One stream.", Start: Testers},
			{Key: "rosters", Name: "Rosters", Description: "Who's on.", Start: Admins},
		}}
	return g, st, logs
}

var (
	admin  = Who{Issuer: issuer, Subject: "admin-1", Admin: true}
	two    = Who{Issuer: issuer, Subject: "listener-2"}
	three  = Who{Issuer: issuer, Subject: "listener-3"}
	nobody = Who{}
)

// TestIntegrationGate: who each choice opens a feature to, each change at
// once; another feature's testers are its own; what the page lists; and
// every change in the audit log, testers named when read.
func TestIntegrationGate(t *testing.T) {
	g, st, _ := gateEnv(t)
	ctx := context.Background()
	want := func(state string, key string, who map[string]Who, open ...string) {
		t.Helper()
		for name, w := range who {
			if got := g.Open(ctx, key, w); got != slices.Contains(open, name) {
				t.Errorf("%s: %s open to %s = %v", state, key, name, got)
			}
		}
	}
	all := map[string]Who{"admin": admin, "two": two, "three": three, "nobody": nobody}

	want("at start", "speaker", all, "admin")
	want("at start", "rosters", all, "admin")
	if _, err := g.AddTester(ctx, by, "speaker", "listener-2"); err != nil {
		t.Fatal(err)
	}
	want("two chosen", "speaker", all, "admin", "two")
	if g.Open(ctx, "rosters", two) {
		t.Error("the speaker's tester has rosters")
	}
	for _, step := range []struct {
		a    Access
		open []string
	}{{Admins, []string{"admin"}}, {Off, nil}, {Everyone, []string{"admin", "two", "three", "nobody"}}, {Testers, []string{"admin", "two"}}} {
		if _, err := g.Set(ctx, by, "speaker", step.a); err != nil {
			t.Fatal(err)
		}
		want(string(step.a), "speaker", all, step.open...)
	}
	if got := g.OpenTo(ctx, two); !slices.Equal(got, []string{"speaker"}) {
		t.Errorf("open to two: %q", got)
	}
	if got := g.OpenTo(ctx, admin); !slices.Equal(got, []string{"speaker", "rosters"}) {
		t.Errorf("open to the admin: %q", got)
	}
	if _, err := g.Set(ctx, by, "speaker", "most"); err != ErrAccess {
		t.Errorf("no such choice: %v", err)
	}
	if _, err := g.Set(ctx, by, "nothing", Everyone); err != ErrNoFeature {
		t.Errorf("no such feature: %v", err)
	}
	if added, err := g.AddTester(ctx, by, "speaker", "listener-2"); added || err != nil {
		t.Errorf("chosen twice: %v %v", added, err)
	}
	if _, err := g.AddTester(ctx, by, "speaker", "nobody-9"); err != ErrNoAccount {
		t.Errorf("no such account: %v", err)
	}
	if _, err := g.AddTester(ctx, by, "speaker", "listener-3"); err != nil {
		t.Fatal(err)
	}
	list, err := g.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Key != "speaker" || list[0].Access != Testers || list[1].Access != Admins ||
		!slices.Equal(list[0].Testers, []Tester{{ID: "listener-2", Name: "Made Up Two"}, {ID: "listener-3", Name: "three@example.test"}}) ||
		len(list[1].Testers) != 0 {
		t.Errorf("list: %+v", list)
	}
	if removed, err := g.RemoveTester(ctx, by, "speaker", "listener-3"); !removed || err != nil {
		t.Errorf("remove: %v %v", removed, err)
	}
	if removed, _ := g.RemoveTester(ctx, by, "speaker", "listener-3"); removed {
		t.Error("removed twice")
	}

	// The log: each change, who and what; a tester by their account, named
	// as it is now, and "deleted user" once it's gone.
	if _, err := st.DeleteAccount(ctx, issuer, by, "listener-3", nil); err != nil {
		t.Fatal(err)
	}
	entries, err := st.AuditEntries(ctx, store.AuditFilter{Kind: store.AuditFeature, Oldest: true, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, e := range entries {
		var parts []string
		for _, c := range e.Changes {
			parts = append(parts, c.Field+" "+string(c.Before)+">"+string(c.After))
		}
		lines = append(lines, e.Thing+" "+e.Label+" "+e.Action+": "+strings.Join(parts, ", ")+" by "+e.By.Subject)
	}
	wantLines := []string{
		`speaker Play on a speaker changed: tester null>"Made Up Two" by admin-1`,
		`speaker Play on a speaker changed: access "testers">"admins" by admin-1`,
		`speaker Play on a speaker changed: access "admins">"off" by admin-1`,
		`speaker Play on a speaker changed: access "off">"everyone" by admin-1`,
		`speaker Play on a speaker changed: access "everyone">"testers" by admin-1`,
		`speaker Play on a speaker changed: tester null>"deleted user" by admin-1`,
		`speaker Play on a speaker changed: tester "deleted user">null by admin-1`,
	}
	if !slices.Equal(lines, wantLines) {
		t.Errorf("the log:\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(wantLines, "\n"))
	}
	// The entries themselves hold the subject, never a name.
	var raw []byte
	if err := st.Pool.QueryRow(ctx, `SELECT jsonb_agg(changes)::text FROM audit_log WHERE kind = 'feature'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("Made Up")) || bytes.Contains(raw, []byte("@example")) || !bytes.Contains(raw, []byte(`"listener-2"`)) {
		t.Errorf("the entries hold %s", raw)
	}
}

// TestIntegrationGateAccounts: an admin is one now; a tester disabled
// drops out and isn't one again when enabled; deleting an account takes it
// off; a speaker's link checks the account as the stream opens.
func TestIntegrationGateAccounts(t *testing.T) {
	g, st, logs := gateEnv(t)
	ctx := context.Background()
	if _, err := g.AddTester(ctx, by, "speaker", "listener-2"); err != nil {
		t.Fatal(err)
	}
	tok, _, ok := g.LinkFor(ctx, "speaker", two)
	if !ok || tok == "" {
		t.Fatal("no link for a tester")
	}
	if _, _, ok := g.LinkFor(ctx, "speaker", three); ok {
		t.Error("a link for a listener who isn't a tester")
	}
	if !g.LinkOpen(ctx, "speaker", tok) {
		t.Error("the tester's link doesn't open")
	}
	if _, err := st.Pool.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE subject = 'listener-2'`); err != nil {
		t.Fatal(err)
	}
	if g.LinkOpen(ctx, "speaker", tok) {
		t.Error("a disabled tester's link opens")
	}
	if _, err := st.Pool.Exec(ctx, `UPDATE accounts SET status = 'active' WHERE subject = 'listener-2'`); err != nil {
		t.Fatal(err)
	}
	if g.LinkOpen(ctx, "speaker", tok) || g.Open(ctx, "speaker", two) {
		t.Error("a tester disabled and enabled is one again")
	}
	if _, err := g.AddTester(ctx, by, "speaker", "listener-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE subject = 'listener-3'`); err != nil {
		t.Fatal(err)
	}
	if _, err := g.AddTester(ctx, by, "speaker", "listener-3"); err != ErrNoAccount {
		t.Errorf("a disabled account chosen: %v", err)
	}
	// An admin's link stops once they're not one.
	atok, _, ok := g.LinkFor(ctx, "speaker", admin)
	if !ok || !g.LinkOpen(ctx, "speaker", atok) {
		t.Fatal("the admin's link")
	}
	if _, err := st.Pool.Exec(ctx, `UPDATE accounts SET role = 'listener' WHERE subject = 'admin-1'`); err != nil {
		t.Fatal(err)
	}
	if g.LinkOpen(ctx, "speaker", atok) {
		t.Error("the link of an admin made a listener opens")
	}
	// At Everyone, any link opens, a token or none, and none is given.
	if _, err := g.Set(ctx, by, "speaker", Everyone); err != nil {
		t.Fatal(err)
	}
	if !g.LinkOpen(ctx, "speaker", "") || !g.LinkOpen(ctx, "speaker", "made-up") {
		t.Error("at Everyone, a link doesn't open")
	}
	if tok, _, ok := g.LinkFor(ctx, "speaker", nobody); !ok || tok != "" {
		t.Errorf("at Everyone: %q %v", tok, ok)
	}
	if strings.Contains(logs.String(), tok) {
		t.Error("a log line holds a token")
	}
}

// TestIntegrationGateLeftOver (R143a, R143d): a setting and testers left by
// a feature no longer declared open nothing and go at the next start, with
// a line in the log; unreadable, every feature is Off, logged, and the
// page's list fails rather than show a choice that may not be so.
func TestIntegrationGateLeftOver(t *testing.T) {
	g, st, logs := gateEnv(t)
	ctx := context.Background()
	if _, err := g.Set(ctx, by, "rosters", Everyone); err != nil {
		t.Fatal(err)
	}
	if _, err := g.AddTester(ctx, by, "rosters", "listener-2"); err != nil {
		t.Fatal(err)
	}
	g.Declared = g.Declared[:1]
	if g.Open(ctx, "rosters", two) || slices.Contains(g.OpenTo(ctx, admin), "rosters") {
		t.Error("an undeclared feature is open")
	}
	if _, err := g.Set(ctx, by, "rosters", Off); err != ErrNoFeature {
		t.Errorf("an undeclared feature changed: %v", err)
	}
	if err := g.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM feature_access) + (SELECT count(*) FROM feature_testers)`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows left, %v", n, err)
	}
	if !strings.Contains(logs.String(), `"settings":1,"testers":1`) {
		t.Errorf("the prune's line: %s", logs.String())
	}

	// Nothing declared: nothing listed, nothing open.
	none := &Gate{Store: st, Issuer: issuer, Declared: []Feature{}}
	if l, err := none.List(ctx); err != nil || len(l) != 0 {
		t.Errorf("nothing declared: %v %v", l, err)
	}
	if got := none.OpenTo(ctx, admin); got == nil || len(got) != 0 {
		t.Errorf("nothing declared, open: %#v", got)
	}

	// Unreadable.
	if _, err := g.Set(ctx, by, "speaker", Everyone); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `ALTER TABLE feature_access RENAME TO feature_access_away`); err != nil {
		t.Fatal(err)
	}
	if a := g.Access(ctx, "speaker"); a != Off {
		t.Errorf("unreadable: %q", a)
	}
	if g.LinkOpen(ctx, "speaker", "") {
		t.Error("unreadable, the stream opens")
	}
	if _, err := g.List(ctx); err == nil {
		t.Error("unreadable, the list says nothing's wrong")
	}
	if !strings.Contains(logs.String(), "a feature's setting can't be read, so it's off") {
		t.Error("unreadable, nothing logged")
	}
	if _, err := st.Pool.Exec(ctx, `ALTER TABLE feature_access_away RENAME TO feature_access`); err != nil {
		t.Fatal(err)
	}
	if a := g.Access(ctx, "speaker"); a != Everyone {
		t.Errorf("readable again: %q", a)
	}
}
