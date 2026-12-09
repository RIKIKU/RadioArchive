package account

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/oidcclient"
	"github.com/RIKIKU/RadioArchive/internal/oidcclient/oidctest"
	"github.com/RIKIKU/RadioArchive/internal/store"
)

// postLogout posts a logout token as Authentik does: a form, server to
// server, with no cookie and no Origin.
func (w *world) postLogout(t *testing.T, token string) (int, logoutError, http.Header) {
	t.Helper()
	r, _ := http.NewRequest("POST", w.app.URL+BackchannelLogoutPath, strings.NewReader(url.Values{"logout_token": {token}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var e logoutError
	b, _ := io.ReadAll(resp.Body)
	if len(b) > 0 {
		_ = json.Unmarshal(b, &e)
	}
	return resp.StatusCode, e, resp.Header
}

// sids are the Authentik sessions the radio's sessions signed in from.
func (w *world) sids() map[string]bool {
	w.ss.mu.Lock()
	defer w.ss.mu.Unlock()
	m := map[string]bool{}
	for _, r := range w.ss.rows {
		m[r.se.AuthentikSID] = true
	}
	return m
}

// Each rule of section 2.6 refuses a token that breaks it with 400
// invalid_request and the rule's fixed text, and ends no session (ADR
// 0066).
func TestBackchannelLogoutRefused(t *testing.T) {
	w := newWorld(t)
	w.signIn(t, "/")
	_, row := w.ss.only(t)
	sid := row.se.AuthentikSID
	good := func(edit map[string]any) string { return w.p.LogoutToken(t, subject, sid, edit, false) }
	idToken := w.p.IDToken(t, subject, oidctest.ClientID, w.p.Issuer())
	cases := []struct {
		name, token, reason string
	}{
		{"no token", "", "no logout_token"},
		{"not a JWT", "not.a.jwt", "not a JWT"},
		{"another key", w.p.LogoutToken(t, subject, sid, nil, true), "bad signature"},
		{"wrong iss", good(map[string]any{"iss": "https://auth.example.test/application/o/other/"}), "wrong iss"},
		{"wrong aud", good(map[string]any{"aud": "pagerarchive"}), "wrong aud"},
		{"expired", good(map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}), "expired"},
		{"no exp", good(map[string]any{"exp": nil}), "expired"},
		{"no iat", good(map[string]any{"iat": nil}), "no iat"},
		{"no events", good(map[string]any{"events": nil}), "no events claim, or not an object"},
		{"events not an object", good(map[string]any{"events": "logout"}), "no events claim, or not an object"},
		{"events without the event", good(map[string]any{"events": map[string]any{"http://example.test/other": map[string]any{}}}),
			"its events claim has no back-channel logout event object"},
		{"the event not an object", good(map[string]any{"events": map[string]any{oidcclient.LogoutEvent: "yes"}}),
			"its events claim has no back-channel logout event object"},
		{"a nonce", good(map[string]any{"nonce": "n"}), "it has a nonce: an ID token, not a logout token"},
		{"an ID token", idToken, "no events claim, or not an object"},
		{"neither sub nor sid", good(map[string]any{"sub": nil, "sid": nil}), "neither sub nor sid"},
		{"sid not a string", good(map[string]any{"sid": 7}), "sid isn't a string"},
	}
	for _, c := range cases {
		code, e, h := w.postLogout(t, c.token)
		if code != http.StatusBadRequest || e.Code != "invalid_request" || e.Description != c.reason {
			t.Errorf("%s: %d %+v, want 400 invalid_request %q", c.name, code, e, c.reason)
		}
		if h.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control %q", c.name, h.Get("Cache-Control"))
		}
		if w.ss.count() != 1 {
			t.Fatalf("%s ended the session", c.name)
		}
	}
	// A body over 16 KiB isn't read.
	code, e, _ := w.postLogout(t, good(nil)+strings.Repeat("x", 16<<10))
	if code != http.StatusBadRequest || e.Description != "not a form of at most 16 KiB" {
		t.Errorf("too big: %d %+v", code, e)
	}
	if !strings.Contains(w.logs.String(), `"reason":"wrong aud"`) {
		t.Errorf("the refusal's reason isn't logged:\n%s", w.logs)
	}
	if w.ss.count() != 1 {
		t.Fatal("a refused token ended the session")
	}
}

// A sub with a sid ends the radio's sessions from that Authentik session
// only; a sub alone ends all the account's; a sid alone ends nothing (ADR
// 0066). Each signed-out browser finds itself signed out at its next
// request, and another account's session stays.
func TestBackchannelLogoutEnds(t *testing.T) {
	w := newWorld(t)
	w.signIn(t, "/")
	_, first := w.ss.only(t)
	if first.se.AuthentikSID == "" {
		t.Fatal("the session didn't keep the ID token's sid")
	}
	w.signIn(t, "/") // the same browser's cookie now names the second session
	if w.ss.count() != 2 || len(w.sids()) != 2 {
		t.Fatalf("two sign-ins: %d sessions, sids %v", w.ss.count(), w.sids())
	}
	other := []byte(strings.Repeat("o", 32))
	if err := w.ss.StartListenerSession(t.Context(), other, store.ListenerSession{Issuer: w.p.Issuer(), Subject: "43",
		AuthentikSID: first.se.AuthentikSID, Expires: w.clk.now().Add(time.Hour)}, ""); err != nil {
		t.Fatal(err)
	}

	// A sid alone: 200, and nothing ends.
	if code, _, h := w.postLogout(t, w.p.LogoutToken(t, "", first.se.AuthentikSID, map[string]any{"sub": nil}, false)); code != 200 || h.Get("Cache-Control") != "no-store" {
		t.Errorf("a sid alone = %d", code)
	}
	if w.ss.count() != 3 {
		t.Fatalf("a sid alone ended sessions: %d left", w.ss.count())
	}
	// The first sign-in's Authentik session: only its session ends; the
	// browser's (the second) and the other account's stay.
	if code, _, _ := w.postLogout(t, w.p.LogoutToken(t, subject, first.se.AuthentikSID, nil, false)); code != 200 {
		t.Errorf("sub and sid = %d", code)
	}
	if w.ss.count() != 2 {
		t.Fatalf("after sub and sid: %d sessions, sids %v", w.ss.count(), w.sids())
	}
	if st := w.state(t); st.Account == nil {
		t.Fatal("the second session ended too")
	}
	// Again: nothing left to end, still 200.
	if code, _, _ := w.postLogout(t, w.p.LogoutToken(t, subject, first.se.AuthentikSID, nil, false)); code != 200 || w.ss.count() != 2 {
		t.Errorf("again = %d, %d sessions", code, w.ss.count())
	}
	// The account alone: all its sessions end; the browser is signed out.
	if code, _, _ := w.postLogout(t, w.p.LogoutToken(t, subject, "", map[string]any{"sid": nil}, false)); code != 200 {
		t.Errorf("sub alone = %d", code)
	}
	if st := w.state(t); st.Account != nil {
		t.Error("still signed in after the account's sessions ended")
	}
	if w.ss.count() != 1 {
		t.Errorf("after sub alone: %d sessions, want the other account's", w.ss.count())
	}
	if !strings.Contains(w.logs.String(), `"sessions_ended":1`) || !strings.Contains(w.logs.String(), `"by_session":false`) {
		t.Errorf("the ending isn't logged:\n%s", w.logs)
	}
}

// Authentik out of reach: 503, since the token can't be checked either
// way. The store failing: 500.
func TestBackchannelLogoutUnavailable(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	w := newWorld(t)
	svc, err := New(Config{AppURL: mustURL(t, w.app.URL),
		OIDC:     &oidcclient.Client{Issuer: gone.URL + "/application/o/radioarchive/", ClientID: oidctest.ClientID, HTTP: http.DefaultClient},
		Sessions: w.ss, Profiles: w.db, Accounts: w.acc, Catalogue: catalogue{}, Secret: []byte(clientSecret), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", BackchannelLogoutPath, strings.NewReader("logout_token="+w.p.LogoutToken(t, subject, "s", nil, false)))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	svc.backchannelLogout(rec, r)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("Authentik gone = %d %s", rec.Code, rec.Body)
	}

	w.ss.refuse = errors.New("the database is down")
	if code, e, _ := w.postLogout(t, w.p.LogoutToken(t, subject, "s", nil, false)); code != http.StatusInternalServerError || e.Code != "server_error" {
		t.Errorf("the store down = %d %+v", code, e)
	}
}

// Authentik 2026.11 sends a logout token to every client that signed in
// during the Authentik session, also when the client's own session is long
// gone (ADR 0078). A token naming a session or an account the radio no
// longer holds is a success that ends nothing: 200, one info line, no
// warning or error, and other sessions stay.
func TestBackchannelLogoutNothingHeld(t *testing.T) {
	w := newWorld(t)
	w.signIn(t, "/")
	_, row := w.ss.only(t)
	w.logs.Reset()
	cases := []struct{ name, token string }{
		{"a sid it never held", w.p.LogoutToken(t, subject, "a-session-the-radio-never-saw", nil, false)},
		{"an account with no sessions", w.p.LogoutToken(t, "99", "another-session", nil, false)},
		{"an account alone with no sessions", w.p.LogoutToken(t, "99", "", map[string]any{"sid": nil}, false)},
	}
	for _, c := range cases {
		code, e, h := w.postLogout(t, c.token)
		if code != http.StatusOK || e.Code != "" || h.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %+v, Cache-Control %q; want 200 with no body", c.name, code, e, h.Get("Cache-Control"))
		}
	}
	if w.ss.count() != 1 || w.sids()[row.se.AuthentikSID] != true {
		t.Fatalf("a token for nothing held ended the radio's session: %d left", w.ss.count())
	}
	if st := w.state(t); st.Account == nil {
		t.Fatal("the browser was signed out")
	}
	lines := strings.Split(strings.TrimSpace(w.logs.String()), "\n")
	ended := 0
	for _, l := range lines {
		var rec struct {
			Level string `json:"level"`
			Msg   string `json:"msg"`
			Ended *int   `json:"sessions_ended"`
		}
		if err := json.Unmarshal([]byte(l), &rec); err != nil {
			t.Fatalf("not a log line: %q", l)
		}
		if rec.Level != "INFO" && rec.Level != "DEBUG" {
			t.Errorf("logged at %s: %s", rec.Level, l)
		}
		if rec.Msg == "back-channel logout: sessions ended" {
			if rec.Ended == nil || *rec.Ended != 0 {
				t.Errorf("sessions_ended isn't 0: %s", l)
			}
			ended++
		}
	}
	if ended != len(cases) {
		t.Errorf("%d info lines for %d tokens:\n%s", ended, len(cases), w.logs)
	}
}
