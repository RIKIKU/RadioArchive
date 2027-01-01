package features

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

const secret = "made-up-client-secret-0123456789"

func clockAt(t *time.Time) func() time.Time { return func() time.Time { return *t } }

// A token names its account, works for LinkLife and no longer, for its own
// feature only, and only as Issue made it (ADR 0082).
func TestLinks(t *testing.T) {
	now := time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)
	l, err := NewLinks([]byte(secret), clockAt(&now))
	if err != nil {
		t.Fatal(err)
	}
	tok, exp := l.Issue(Speaker, "subject-42")
	if want := now.Add(7 * 24 * time.Hour); !exp.Equal(want) {
		t.Errorf("expires %s, want %s", exp, want)
	}
	if strings.ContainsAny(tok, "+/=") {
		t.Errorf("token %q isn't URL-safe", tok)
	}
	if s, ok := l.Check(Speaker, tok); !ok || s != "subject-42" {
		t.Errorf("check = %q %v", s, ok)
	}
	if _, ok := l.Check("rosters", tok); ok {
		t.Error("a speaker's token opens another feature")
	}
	// Every byte counts: one changed anywhere and it opens nothing.
	raw, _ := base64.RawURLEncoding.DecodeString(tok)
	for i := range raw {
		b := append([]byte(nil), raw...)
		b[i] ^= 1
		if _, ok := l.Check(Speaker, base64.RawURLEncoding.EncodeToString(b)); ok {
			t.Errorf("byte %d changed, the token still opens", i)
		}
	}
	for _, bad := range []string{"", "x", tok[:len(tok)-1], tok + "A", strings.Repeat("A", 2000), "not base64 at all!"} {
		if _, ok := l.Check(Speaker, bad); ok {
			t.Errorf("%q opens", bad)
		}
	}
	// Another secret's tokens open nothing here.
	other, _ := NewLinks([]byte("another-made-up-secret-987654321"), clockAt(&now))
	if _, ok := other.Check(Speaker, tok); ok {
		t.Error("another key's token opens")
	}
	// Up to the second before it expires, and not from then.
	now = exp.Add(-time.Second)
	if _, ok := l.Check(Speaker, tok); !ok {
		t.Error("a second before it expires, it doesn't open")
	}
	now = exp
	if _, ok := l.Check(Speaker, tok); ok {
		t.Error("expired, it opens")
	}
	var none *Links
	if _, ok := none.Check(Speaker, tok); ok {
		t.Error("no links, it opens")
	}
	if _, err := NewLinks([]byte("short"), nil); err == nil {
		t.Error("a short secret makes a key")
	}
}

// With no store, or none at all, every feature is Off and nothing opens.
func TestNoGate(t *testing.T) {
	ctx := context.Background()
	for _, g := range []*Gate{nil, {}} {
		if a := g.Access(ctx, Speaker); a != Off {
			t.Errorf("access %q", a)
		}
		if got := g.OpenTo(ctx, Who{Subject: "1", Admin: true}); len(got) != 0 {
			t.Errorf("open to an admin: %q", got)
		}
		if g.StreamAllowed(ctx, "") {
			t.Error("the stream opens")
		}
		if _, _, ok := g.LinkFor(ctx, Speaker, Who{Subject: "1", Admin: true}); ok {
			t.Error("a link is given")
		}
	}
}

func TestAccessValid(t *testing.T) {
	for _, a := range Accesses {
		if !a.Valid() {
			t.Errorf("%q isn't valid", a)
		}
	}
	for _, a := range []Access{"", "Everyone", "all", "testers "} {
		if a.Valid() {
			t.Errorf("%q is valid", a)
		}
	}
	// Each declared feature has a key, a name, a line and a valid start.
	seen := map[string]bool{}
	for _, f := range Declared {
		if f.Key == "" || f.Key != strings.ToLower(f.Key) || f.Name == "" || f.Description == "" || !f.Start.Valid() || seen[f.Key] {
			t.Errorf("declared %+v", f)
		}
		seen[f.Key] = true
	}
	if f, ok := (&Gate{}).Find(Speaker); !ok || f.Start != Testers {
		t.Errorf("the speaker starts at %q, want chosen testers", f.Start)
	}
}
