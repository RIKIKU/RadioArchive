package account

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/oidcclient"
	"github.com/RIKIKU/RadioArchive/internal/store"
)

// A fireground link, two channels, dispatch first: what the silent check
// must bring back untouched (R101, R103).
const firegroundLink = "/?fireground=508&fireground=540"

func silentWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.svc.cfg.SilentSignIn = true // PAGERARCHIVE_URL set
	return w
}

// silentStart is the page's hop: /auth/signin?silent=1, and where it sends
// the browser.
func (w *world) silentStart(t *testing.T, ret string) *url.URL {
	t.Helper()
	resp := w.do(t, "GET", "/auth/signin?silent=1&return="+url.QueryEscape(ret), "")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("GET /auth/signin?silent=1 = %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	return mustURL(t, resp.Header.Get("Location"))
}

// The silent check asks Authentik with prompt=none, and changes nothing
// else about the request; a sign-in the listener starts never carries it.
func TestSilentSignInAsksPromptNone(t *testing.T) {
	w := silentWorld(t)
	silent := w.silentStart(t, firegroundLink).Query()
	resp := w.do(t, "GET", "/auth/signin?return="+url.QueryEscape(firegroundLink), "")
	plain := mustURL(t, resp.Header.Get("Location")).Query()

	if got := silent.Get("prompt"); got != "none" {
		t.Errorf("silent prompt = %q, want none", got)
	}
	if plain.Has("prompt") {
		t.Errorf("a sign-in the listener starts asks prompt=%q", plain.Get("prompt"))
	}
	keys := func(q url.Values) string {
		var k []string
		for n := range q {
			if n != "prompt" {
				k = append(k, n)
			}
		}
		sort.Strings(k)
		return strings.Join(k, ",")
	}
	if keys(silent) != keys(plain) {
		t.Errorf("silent asks %s, a plain sign-in %s: want the same, but prompt", keys(silent), keys(plain))
	}
	for _, k := range []string{"client_id", "redirect_uri", "response_type", "scope", "code_challenge_method"} {
		if silent.Get(k) != plain.Get(k) {
			t.Errorf("%s: silent %q, plain %q", k, silent.Get(k), plain.Get(k))
		}
	}
}

// With an Authentik session, the silent check signs the listener in, back
// at the very address the page was on, with its parameters.
func TestSilentSignInSucceeds(t *testing.T) {
	w := silentWorld(t)
	code, state := w.p.Grant(t, w.silentStart(t, firegroundLink).String())
	resp := w.do(t, "GET", "/auth/callback?code="+code+"&state="+state, "")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != firegroundLink {
		t.Fatalf("callback = %d to %q, want 303 to %s", resp.StatusCode, resp.Header.Get("Location"), firegroundLink)
	}
	if cookieNamed(resp, sessionCookie) == nil {
		t.Fatal("no session cookie")
	}
	if st := w.state(t); st.Account == nil || st.Account.ID != subject {
		t.Fatalf("not signed in: %+v", st)
	}
}

// Whatever goes wrong, the silent check comes back quietly: to the page's
// own address, signed out, with no failure notice, and the sign-in cookie
// gone.
func TestSilentSignInFailsQuietly(t *testing.T) {
	for _, e := range []string{"login_required", "consent_required", "interaction_required", "access_denied", "server_error"} {
		t.Run(e, func(t *testing.T) {
			w := silentWorld(t)
			_, state := w.p.Grant(t, w.silentStart(t, firegroundLink).String())
			resp := w.do(t, "GET", "/auth/callback?error="+e+"&state="+state, "")
			quiet(t, resp)
			if !strings.Contains(w.logs.String(), `"level":"DEBUG"`) || strings.Contains(w.logs.String(), "refused by Authentik") {
				t.Errorf("a silent %s isn't logged at debug alone:\n%s", e, w.logs)
			}
		})
	}
	t.Run("token doesn't verify", func(t *testing.T) {
		w := silentWorld(t)
		w.p.SetNonce("not-the-one-sent")
		code, state := w.p.Grant(t, w.silentStart(t, firegroundLink).String())
		quiet(t, w.do(t, "GET", "/auth/callback?code="+code+"&state="+state, ""))
	})
	t.Run("account disabled", func(t *testing.T) {
		w := silentWorld(t)
		w.acc.set(w.p.Issuer(), subject, "listener", store.StatusDisabled)
		code, state := w.p.Grant(t, w.silentStart(t, firegroundLink).String())
		quiet(t, w.do(t, "GET", "/auth/callback?code="+code+"&state="+state, ""))
	})
	t.Run("Authentik unreachable", func(t *testing.T) {
		w := silentWorld(t)
		w.svc.cfg.OIDC = &oidcclient.Client{Issuer: "http://127.0.0.1:1/application/o/radioarchive/", ClientID: "radioarchive",
			ClientSecret: clientSecret, RedirectURL: w.app.URL + "/auth/callback", HTTP: http.DefaultClient}
		quiet(t, w.do(t, "GET", "/auth/signin?silent=1&return="+url.QueryEscape(firegroundLink), ""))
	})
	t.Run("sign-in off", func(t *testing.T) {
		w := silentWorld(t)
		w.svc.cfg.OIDC = nil
		quiet(t, w.do(t, "GET", "/auth/signin?silent=1&return="+url.QueryEscape(firegroundLink), ""))
	})
}

func quiet(t *testing.T, resp *http.Response) {
	t.Helper()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != firegroundLink {
		t.Errorf("= %d to %q, want 303 back to %s", resp.StatusCode, resp.Header.Get("Location"), firegroundLink)
	}
	if cookieNamed(resp, sessionCookie) != nil {
		t.Error("a session cookie was set")
	}
	if c := cookieNamed(resp, signInCookie); c != nil && c.MaxAge >= 0 {
		t.Error("the sign-in cookie was kept")
	}
}

// Standalone (PAGERARCHIVE_URL unset), silent=1 is an ordinary sign-in:
// no prompt=none, and a refusal shows the failure notice as ever.
func TestSilentSignInStandalone(t *testing.T) {
	w := newWorld(t)
	resp := w.do(t, "GET", "/auth/signin?silent=1&return="+url.QueryEscape(firegroundLink), "")
	u := mustURL(t, resp.Header.Get("Location"))
	if u.Query().Has("prompt") {
		t.Errorf("standalone asks prompt=%q", u.Query().Get("prompt"))
	}
	_, state := w.p.Grant(t, u.String())
	if resp := w.do(t, "GET", "/auth/callback?error=login_required&state="+state, ""); resp.Header.Get("Location") != signInFailed {
		t.Errorf("standalone refusal to %q, want %s", resp.Header.Get("Location"), signInFailed)
	}
}

// A silent check can't send the browser off the site, or round again.
func TestSilentSignInReturn(t *testing.T) {
	for ret, want := range map[string]string{"//evil.example/": "/", "/auth/signin?silent=1": "/", "https://evil.example/": "/"} {
		w := silentWorld(t)
		_, state := w.p.Grant(t, w.silentStart(t, ret).String())
		if resp := w.do(t, "GET", "/auth/callback?error=login_required&state="+state, ""); resp.Header.Get("Location") != want {
			t.Errorf("return %q: to %q, want %q", ret, resp.Header.Get("Location"), want)
		}
	}
}
