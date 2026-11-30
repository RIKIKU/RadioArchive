package account

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/store"
)

// Beside PagerArchive (R103, R107; ADR 0066), only PagerArchive's users,
// by the blueprint's pagerarchive_user claim, and radio admins may use the
// radio: in the browser, with the app's token and with the module's.

func paWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.svc.cfg.SilentSignIn = true     // PAGERARCHIVE_URL set
	w.svc.cfg.PagerArchiveOnly = true // likewise
	return w
}

// makeAdmin gives the listener an admin's row, as an earlier sign-in and a
// promotion would have.
func (w *world) makeAdmin() {
	w.acc.mu.Lock()
	defer w.acc.mu.Unlock()
	w.acc.rows[w.key()] = store.Account{Issuer: w.p.Issuer(), Subject: subject, Email: email, Role: store.RoleAdmin, Status: store.StatusActive}
}

func (w *world) moduleAdmin(t *testing.T, token string) (Admin, error) {
	t.Helper()
	r := httptest.NewRequest("GET", "/api/v1/admin/systems", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	return w.svc.Admin(httptest.NewRecorder(), r)
}

const noClaimHint = "no pagerarchive_user claim"

// A member signs in, in the browser and with the app's token, and their
// row is made as ever.
func TestPagerArchiveMemberAdmitted(t *testing.T) {
	w := paWorld(t)
	w.p.SetClaim("pagerarchive_user", true)
	resp := w.signIn(t, "/?set=1001")
	if resp.Header.Get("Location") != "/?set=1001" || cookieNamed(resp, sessionCookie) == nil {
		t.Fatalf("a member's sign-in = %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if _, ok := w.acc.get(w.p.Issuer(), subject); !ok {
		t.Fatal("no row for the member")
	}

	w = paWorld(t)
	tok := w.p.AppAccessToken(t, subject, map[string]any{"pagerarchive_user": true}, false)
	if code, st, _ := w.appState(t, tok); code != http.StatusOK || st.Account == nil {
		t.Fatalf("a member's app token = %d %+v", code, st)
	}
	if _, ok := w.acc.get(w.p.Issuer(), subject); !ok {
		t.Fatal("no row for the member's app")
	}
	// A member who isn't an admin is refused by the module as ever: for
	// not being an admin.
	if _, err := w.moduleAdmin(t, w.p.ModuleAccessToken(t, subject, map[string]any{"pagerarchive_user": true}, false)); !errors.Is(err, ErrNotAdmin) {
		t.Errorf("a member's module token: %v, want ErrNotAdmin", err)
	}
}

// A non-member, by a false claim or none at all, is refused everywhere,
// and is given no row. The refusal's page is the Listen page's notice; a
// missing claim logs the blueprint hint, once.
func TestPagerArchiveNonMemberRefused(t *testing.T) {
	for name, claim := range map[string]any{"false": false, "absent": nil, "not a boolean": "true"} {
		t.Run(name, func(t *testing.T) {
			w := paWorld(t)
			w.p.SetClaim("pagerarchive_user", claim)
			resp := w.signIn(t, "/?set=1001")
			if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != signInNotPagerArchive {
				t.Errorf("sign-in = %d to %q, want 303 to %s", resp.StatusCode, resp.Header.Get("Location"), signInNotPagerArchive)
			}
			if cookieNamed(resp, sessionCookie) != nil || w.ss.count() != 0 {
				t.Error("a refused sign-in has a session")
			}
			if _, ok := w.acc.get(w.p.Issuer(), subject); ok {
				t.Error("a refused sign-in made an account row")
			}
			if st := w.state(t); st.Account != nil {
				t.Errorf("signed in: %+v", st.Account)
			}

			edit := map[string]any{"pagerarchive_user": claim}
			if claim == nil {
				edit = nil
			}
			code, _, h := w.appState(t, w.p.AppAccessToken(t, subject, edit, false))
			if code != http.StatusUnauthorized || !strings.Contains(h.Get("WWW-Authenticate"), "invalid_token") {
				t.Errorf("the app's token = %d %q, want 401 invalid_token", code, h.Get("WWW-Authenticate"))
			}
			if resp := w.appPut(t, w.p.AppAccessToken(t, subject, edit, false), `{"v":1,"talkgroups":[]}`); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("the app's save = %d, want 401", resp.StatusCode)
			}
			if _, ok := w.acc.get(w.p.Issuer(), subject); ok {
				t.Error("a refused app token made an account row")
			}
			if _, err := w.moduleAdmin(t, w.p.ModuleAccessToken(t, subject, edit, false)); !errors.Is(err, ErrNotPagerArchiveUser) {
				t.Errorf("the module's token: %v, want ErrNotPagerArchiveUser", err)
			}

			hints := strings.Count(w.logs.String(), noClaimHint)
			if want := map[bool]int{true: 1, false: 0}[claim == nil]; hints != want {
				t.Errorf("the blueprint hint is logged %d times, want %d:\n%s", hints, want, w.logs)
			}
		})
	}
}

// A listener row from before (signed in before the release, or while a
// member) doesn't admit a non-member either.
func TestPagerArchiveListenerRowRefused(t *testing.T) {
	w := paWorld(t)
	w.p.SetClaim("pagerarchive_user", true)
	w.signIn(t, "/")
	w.do(t, "POST", "/auth/signout", "", "Origin", w.app.URL)
	w.p.SetClaim("pagerarchive_user", false)
	if resp := w.signIn(t, "/"); resp.Header.Get("Location") != signInNotPagerArchive {
		t.Errorf("a listener no longer a member: to %q", resp.Header.Get("Location"))
	}
}

// Radio admins are always admitted, with the claim false or missing
// (owner, 2026-11-30), so the operator's account and an admin can't be
// locked out. A disabled admin is refused as disabled, as anyone is.
func TestPagerArchiveAdminAdmitted(t *testing.T) {
	for name, claim := range map[string]any{"false": false, "absent": nil} {
		t.Run(name, func(t *testing.T) {
			w := paWorld(t)
			w.makeAdmin()
			w.p.SetClaim("pagerarchive_user", claim)
			resp := w.signIn(t, "/recent")
			if resp.Header.Get("Location") != "/recent" || cookieNamed(resp, sessionCookie) == nil {
				t.Fatalf("an admin's sign-in = %d to %q", resp.StatusCode, resp.Header.Get("Location"))
			}
			if st := w.state(t); st.Account == nil || !st.Account.Admin {
				t.Fatalf("the admin: %+v", st.Account)
			}
			edit := map[string]any{"pagerarchive_user": claim}
			if claim == nil {
				edit = nil
			}
			if a, err := w.moduleAdmin(t, w.p.ModuleAccessToken(t, subject, edit, false)); err != nil || a.Via != ViaModule {
				t.Errorf("an admin's module token: %+v, %v", a, err)
			}
			if code, st, _ := w.appState(t, w.p.AppAccessToken(t, subject, edit, false)); code != http.StatusOK || st.Account == nil || !st.Account.Admin {
				t.Errorf("an admin's app token = %d %+v", code, st)
			}

			w.acc.set(w.p.Issuer(), subject, store.RoleAdmin, store.StatusDisabled)
			if resp := w.signIn(t, "/"); resp.Header.Get("Location") != signInDisabled {
				t.Errorf("a disabled admin: to %q, want %s", resp.Header.Get("Location"), signInDisabled)
			}
			if _, err := w.moduleAdmin(t, w.p.ModuleAccessToken(t, subject, edit, false)); !errors.Is(err, ErrDisabled) {
				t.Errorf("a disabled admin's module token: %v", err)
			}
		})
	}
}

// A disabled listener who isn't a member is told they're disabled, as
// before.
func TestPagerArchiveDisabledNonMember(t *testing.T) {
	w := paWorld(t)
	w.acc.mu.Lock()
	w.acc.rows[w.key()] = store.Account{Issuer: w.p.Issuer(), Subject: subject, Role: store.RoleListener, Status: store.StatusDisabled}
	w.acc.mu.Unlock()
	if resp := w.signIn(t, "/"); resp.Header.Get("Location") != signInDisabled {
		t.Errorf("to %q, want %s", resp.Header.Get("Location"), signInDisabled)
	}
	if _, err := w.moduleAdmin(t, w.p.ModuleAccessToken(t, subject, nil, false)); !errors.Is(err, ErrDisabled) {
		t.Errorf("module: %v", err)
	}
	if code, st, _ := w.appState(t, w.p.AppAccessToken(t, subject, nil, false)); code != http.StatusOK || st.Account != nil {
		t.Errorf("app = %d %+v, want signed out", code, st)
	}
}

// A non-member's silent check is quiet: back where the page was, signed
// out, no notice, no row, and logged at debug only.
func TestPagerArchiveSilentRefusalQuiet(t *testing.T) {
	for name, claim := range map[string]any{"false": false, "absent": nil} {
		t.Run(name, func(t *testing.T) {
			w := paWorld(t)
			w.p.SetClaim("pagerarchive_user", claim)
			code, state := w.p.Grant(t, w.silentStart(t, firegroundLink).String())
			quiet(t, w.do(t, "GET", "/auth/callback?code="+code+"&state="+state, ""))
			if _, ok := w.acc.get(w.p.Issuer(), subject); ok {
				t.Error("a refused silent check made an account row")
			}
			if strings.Contains(w.logs.String(), "sign-in refused: not a PagerArchive user") {
				t.Errorf("a silent refusal is logged as a refused sign-in:\n%s", w.logs)
			}
		})
	}
	// A member's silent check signs in.
	w := paWorld(t)
	w.p.SetClaim("pagerarchive_user", true)
	code, state := w.p.Grant(t, w.silentStart(t, firegroundLink).String())
	resp := w.do(t, "GET", "/auth/callback?code="+code+"&state="+state, "")
	if resp.Header.Get("Location") != firegroundLink || cookieNamed(resp, sessionCookie) == nil {
		t.Errorf("a member's silent check = %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

// Standalone (PAGERARCHIVE_URL unset), the claim isn't read: false or
// missing, anyone signs in, their row is made, and the app and the module
// work as ever. No hint is logged.
func TestPagerArchiveClaimIgnoredStandalone(t *testing.T) {
	for name, claim := range map[string]any{"false": false, "absent": nil} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.p.SetClaim("pagerarchive_user", claim)
			if resp := w.signIn(t, "/?set=1001"); resp.Header.Get("Location") != "/?set=1001" || cookieNamed(resp, sessionCookie) == nil {
				t.Fatalf("standalone sign-in = %d to %q", resp.StatusCode, resp.Header.Get("Location"))
			}
			if _, ok := w.acc.get(w.p.Issuer(), subject); !ok {
				t.Error("no row")
			}
			edit := map[string]any{"pagerarchive_user": claim}
			if claim == nil {
				edit = nil
			}
			if code, st, _ := w.appState(t, w.p.AppAccessToken(t, subject, edit, false)); code != http.StatusOK || st.Account == nil {
				t.Errorf("standalone app token = %d %+v", code, st)
			}
			if _, err := w.moduleAdmin(t, w.p.ModuleAccessToken(t, subject, edit, false)); !errors.Is(err, ErrNotAdmin) {
				t.Errorf("standalone module token of a listener: %v, want ErrNotAdmin", err)
			}
			if strings.Contains(w.logs.String(), noClaimHint) {
				t.Error("standalone logs the blueprint hint")
			}
		})
	}
}
