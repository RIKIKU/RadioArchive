package account

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// R137 (ADR 0079): a signed-in account is told the passkey pages when
// they're set (the combined deployment), and nobody else is: not a
// signed-out browser, not a standalone deployment.
func TestPasskeysInTheAccount(t *testing.T) {
	w := newWorld(t)
	w.svc.cfg.Passkeys = PasskeyURLs(mustURL(t, "http://auth.example.test:9000"), mustURL(t, w.app.URL))
	if st := w.state(t); st.Passkeys != nil {
		t.Errorf("signed out: %+v", st.Passkeys)
	}
	if b, _ := io.ReadAll(w.do(t, "GET", AccountPath, "").Body); strings.Contains(string(b), "passkeys") {
		t.Errorf("signed out, the answer names passkeys: %s", b)
	}
	w.signIn(t, "/")
	st := w.state(t)
	if st.Passkeys == nil {
		t.Fatal("signed in: no passkeys")
	}
	// Adding one is the radio's own hop, never the setup flow itself: the
	// flow needs an Authentik session the radio's may have outlived.
	if want := w.app.URL + "/passkeys/add"; st.Passkeys.Add != want {
		t.Errorf("add: %s, want %s", st.Passkeys.Add, want)
	}
	if want := "http://auth.example.test:9000/if/user/settings/credentials"; st.Passkeys.Manage != want {
		t.Errorf("manage: %s, want %s", st.Passkeys.Manage, want)
	}
	// The setup flow's address is the server's alone.
	if b, _ := io.ReadAll(w.do(t, "GET", AccountPath, "").Body); strings.Contains(string(b), "pagerarchive-passkey-setup") {
		t.Errorf("the answer names the setup flow: %s", b)
	}
}

func TestNoPasskeysStandalone(t *testing.T) {
	w := newWorld(t)
	w.signIn(t, "/")
	if st := w.state(t); st.Account == nil || st.Passkeys != nil {
		t.Errorf("standalone, signed in: %+v, passkeys %+v", st.Account, st.Passkeys)
	}
}

// location is a redirect's target, checking its status.
func location(t *testing.T, resp *http.Response, status int) string {
	t.Helper()
	if resp.StatusCode != status {
		t.Fatalf("%s = %d, want %d", resp.Request.URL, resp.StatusCode, status)
	}
	return resp.Header.Get("Location")
}

// R137 (ADR 0079): adding a passkey goes through the radio's own sign-in
// first, whose Authentik passes straight through with a live session and
// asks for sign-in without one, and then on to the setup flow, coming back
// to the return path on APP_URL. A return with its own query comes back
// whole; one off the site, under the sign-in hops or back to the adding
// hops doesn't.
func TestAddingAPasskeySignsInFirst(t *testing.T) {
	const flow = "http://auth.example.test:9000/if/flow/pagerarchive-passkey-setup/"
	for _, c := range []struct {
		name, query, back string
		signedIn          bool
	}{
		{"no return, signed out", "", "/passkeys", false},
		{"no return, signed in", "", "/passkeys", true},
		{"the app's root", "?return=%2F", "/", true},
		{"the bare root", "?return=/", "/", false},
		{"a query of its own", "?return=" + url.QueryEscape("/passkeys?from=app&x=a%26b#added"), "/passkeys?from=app&x=a%26b#added", true},
		{"another site", "?return=" + url.QueryEscape("https://elsewhere.example.test/"), "/", true},
		{"protocol-relative", "?return=" + url.QueryEscape("//elsewhere.example.test/"), "/", true},
		{"the sign-in hops", "?return=" + url.QueryEscape("/auth/signin"), "/", true},
		{"the adding hop", "?return=" + url.QueryEscape("/passkeys/add?return=/"), "/passkeys", true},
		{"the setup hop", "?return=" + url.QueryEscape("/passkeys/%73etup"), "/passkeys", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.svc.cfg.Passkeys = PasskeyURLs(mustURL(t, "http://auth.example.test:9000"), mustURL(t, w.app.URL))
			if c.signedIn {
				w.signIn(t, "/")
			}
			// The hop signs in, never straight to the flow.
			to, err := url.Parse(location(t, w.do(t, "GET", "/passkeys/add"+c.query, ""), http.StatusSeeOther))
			if err != nil || to.IsAbs() || to.Path != "/auth/signin" {
				t.Fatalf("GET /passkeys/add%s goes to %s, want the radio's sign-in", c.query, to)
			}
			resp := w.do(t, "GET", to.RequestURI(), "")
			code, state := w.p.Grant(t, location(t, resp, http.StatusFound))
			// Back from the sign-in, on to the setup hop, then the flow.
			next := location(t, w.do(t, "GET", "/auth/callback?code="+code+"&state="+state, ""), http.StatusSeeOther)
			if !strings.HasPrefix(next, "/passkeys/setup?") {
				t.Fatalf("the sign-in comes back to %s, want the setup hop", next)
			}
			got, err := url.Parse(location(t, w.do(t, "GET", next, ""), http.StatusSeeOther))
			if err != nil || got.Scheme+"://"+got.Host+got.Path != flow {
				t.Fatalf("the setup hop goes to %s, want the setup flow", got)
			}
			if want := w.app.URL + c.back; got.Query().Get("return") != want {
				t.Errorf("the flow comes back to %q, want %q", got.Query().Get("return"), want)
			}
			if st := w.state(t); st.Account == nil {
				t.Error("not signed in after adding")
			}
		})
	}
}

// The setup hop never signs in, so it can't loop: signed out, reached by
// its address or with the session gone, it's the Passkeys page, which
// offers sign-in.
func TestSetupHopSignedOutIsThePasskeysPage(t *testing.T) {
	w := newWorld(t)
	w.svc.cfg.Passkeys = PasskeyURLs(mustURL(t, "http://auth.example.test:9000"), mustURL(t, w.app.URL))
	if to := location(t, w.do(t, "GET", "/passkeys/setup?return=%2F", ""), http.StatusSeeOther); to != "/passkeys" {
		t.Errorf("signed out: %s, want /passkeys", to)
	}
	// The app's bearer token isn't a browser's session either.
	if to := location(t, w.do(t, "GET", "/passkeys/setup", "", "Authorization", "Bearer made-up"), http.StatusSeeOther); to != "/passkeys" {
		t.Errorf("a bearer token: %s, want /passkeys", to)
	}
}

// Standalone, or with sign-in off, there are no passkeys: both hops are
// the Passkeys page, which says so, as the page itself does.
func TestPasskeyHopsWithoutPasskeys(t *testing.T) {
	w := newWorld(t)
	w.signIn(t, "/")
	for _, p := range []string{"/passkeys/add?return=%2F", "/passkeys/setup?return=%2F"} {
		if to := location(t, w.do(t, "GET", p, ""), http.StatusSeeOther); to != "/passkeys" {
			t.Errorf("standalone, GET %s: %s, want /passkeys", p, to)
		}
	}
	off, err := New(Config{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, r := range off.Routes() {
		mux.Handle(r.Pattern, r.Handler)
	}
	for _, p := range []string{"/passkeys/add", "/passkeys/setup"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/passkeys" {
			t.Errorf("sign-in off, GET %s: %d %s, want /passkeys", p, rec.Code, rec.Header().Get("Location"))
		}
	}
}
