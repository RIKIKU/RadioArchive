package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/oidcclient/oidctest"
)

// TestIntegrationPagerArchiveUsersOnly (SPEC.md R103, R107; ADR 0066): the
// binary beside PagerArchive (PAGERARCHIVE_URL set) admits only its users,
// by the pagerarchive_user claim, and radio admins, in the browser, with
// the app's token and with the module's; a refused sign-in has no account
// row.
func TestIntegrationPagerArchiveUsersOnly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := oidctest.New(t, p4ClientSecret, "1", initialAdmin, "Made Up")
	st, logs, srv, _ := binaryServer(t, ctx, p.URL, environ{"INITIAL_ADMIN_EMAIL": initialAdmin, "PAGERARCHIVE_URL": "https://pager.example.test"})
	rows := func(subject string) int {
		t.Helper()
		var n int
		if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE subject = $1`, subject).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// The first admin is one of PagerArchive's users.
	p.SetClaim("pagerarchive_user", true)
	owner, to := signInAs(t, p, srv.URL, "1", initialAdmin, true)
	if to != "/" || !isAdmin(t, owner, srv.URL) {
		t.Fatalf("the owner's sign-in went to %q", to)
	}
	// A member listener signs in.
	if member, to := signInAs(t, p, srv.URL, "2", "member@example.test", true); to != "/" || isAdmin(t, member, srv.URL) {
		t.Fatalf("a member's sign-in went to %q", to)
	}

	// A non-member is refused, with the notice, and has no row.
	p.SetClaim("pagerarchive_user", false)
	if _, to := signInAs(t, p, srv.URL, "3", "other@example.test", true); to != "/?signin=not_pagerarchive" {
		t.Errorf("a non-member's sign-in went to %q", to)
	}
	if n := rows("3"); n != 0 {
		t.Errorf("a refused sign-in made %d account rows", n)
	}
	noClaim := map[string]any{"pagerarchive_user": false}
	if code, b := bearerCall(t, srv.URL, p.AppAccessToken(t, "3", noClaim, false), "GET", "/api/v1/account", ""); code != 401 || !strings.Contains(b, `"invalid_token"`) {
		t.Errorf("a non-member's app token = %d %s, want 401 invalid_token", code, b)
	}
	if code, b := bearerCall(t, srv.URL, p.ModuleAccessToken(t, "3", noClaim, false), "GET", "/api/v1/admin/systems", ""); code != 403 || !strings.Contains(b, `"not_pagerarchive_user"`) {
		t.Errorf("a non-member's module token = %d %s, want 403 not_pagerarchive_user", code, b)
	}
	if n := rows("3"); n != 0 {
		t.Errorf("a refused token made %d account rows", n)
	}

	// The admin, no longer in the group, or with no claim at all, is still
	// admitted everywhere.
	for name, edit := range map[string]map[string]any{"not in the group": noClaim, "no claim": nil} {
		p.SetClaim("pagerarchive_user", edit["pagerarchive_user"])
		if c, to := signInAs(t, p, srv.URL, "1", initialAdmin, true); to != "/" || !isAdmin(t, c, srv.URL) {
			t.Errorf("%s, the admin's sign-in went to %q", name, to)
		}
		if code, b := bearerCall(t, srv.URL, p.ModuleAccessToken(t, "1", edit, false), "GET", "/api/v1/admin/systems", ""); code != 200 {
			t.Errorf("%s, the admin's module token = %d %s", name, code, b)
		}
		if code, b := bearerCall(t, srv.URL, p.AppAccessToken(t, "1", edit, false), "GET", "/api/v1/account", ""); code != 200 || !strings.Contains(b, `"admin":true`) {
			t.Errorf("%s, the admin's app token = %d %s", name, code, b)
		}
	}
	// An admin needs no claim, so nothing's said of it missing. A token of
	// anyone else without it (the mapping not applied) is refused, and
	// says so in the log, once.
	if n := strings.Count(logs.String(), "no pagerarchive_user claim"); n != 0 {
		t.Errorf("the blueprint hint is logged %d times for an admin, want none", n)
	}
	p.SetClaim("pagerarchive_user", nil)
	for range 2 {
		if _, to := signInAs(t, p, srv.URL, "5", "unmapped@example.test", true); to != "/?signin=not_pagerarchive" {
			t.Errorf("a sign-in with no claim went to %q", to)
		}
	}
	if n := strings.Count(logs.String(), "no pagerarchive_user claim"); n != 1 {
		t.Errorf("the blueprint hint is logged %d times, want once", n)
	}
	if n := rows("5"); n != 0 {
		t.Errorf("a sign-in with no claim made %d account rows", n)
	}
}

// TestIntegrationStandaloneIgnoresClaim: standalone, the claim means
// nothing: a token without it, or with it false, signs in and is given its
// row, as ever.
func TestIntegrationStandaloneIgnoresClaim(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := oidctest.New(t, p4ClientSecret, "1", initialAdmin, "Made Up")
	_, _, srv, _ := binaryServer(t, ctx, p.URL, environ{"INITIAL_ADMIN_EMAIL": initialAdmin})
	p.SetClaim("pagerarchive_user", false)
	if c, to := signInAs(t, p, srv.URL, "2", "listener@example.test", true); to != "/" || isAdmin(t, c, srv.URL) {
		t.Errorf("standalone sign-in went to %q", to)
	}
	if code, b := bearerCall(t, srv.URL, p.AppAccessToken(t, "4", map[string]any{"pagerarchive_user": false}, false), "GET", "/api/v1/account", ""); code != 200 || !strings.Contains(b, `"id":"4"`) {
		t.Errorf("standalone app token = %d %s", code, b)
	}
}

// Beside PagerArchive, LISTENER_SIGNUP=true is ignored, with a warning:
// there is no self sign-up (R107; ADR 0066). Standalone, it's as ever.
func TestSignUpIgnoredBesidePagerArchive(t *testing.T) {
	for _, c := range []struct {
		env  environ
		want bool
	}{
		{environ{"PAGERARCHIVE_URL": "https://pager.example.test", "LISTENER_SIGNUP": "true"}, true},
		{environ{"PAGERARCHIVE_URL": "https://pager.example.test", "LISTENER_SIGNUP": " TRUE "}, true},
		{environ{"PAGERARCHIVE_URL": "https://pager.example.test", "LISTENER_SIGNUP": "false"}, false},
		{environ{"PAGERARCHIVE_URL": "https://pager.example.test"}, false},
		{environ{"LISTENER_SIGNUP": "true"}, false},
		{environ{}, false},
	} {
		if got := signUpIgnored(c.env.get); got != c.want {
			t.Errorf("%v: %v, want %v", c.env, got, c.want)
		}
	}
}

// TestIntegrationCatalogueNamesPagerArchive (R102; RadioArchive-Android
// issue #35): beside PagerArchive the catalogue, which the phone app reads
// at start, gives PagerArchive's address and name for its app switcher, as
// the page gives them to the browser. Standalone it names neither.
func TestIntegrationCatalogueNamesPagerArchive(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := oidctest.New(t, p4ClientSecret, "1", initialAdmin, "Made Up")
	for _, c := range []struct {
		name       string
		env        environ
		url, shown string
	}{
		{"beside, named", environ{"PAGERARCHIVE_URL": "https://pager.example.test/", "PAGERARCHIVE_NAME": "Paging"}, "https://pager.example.test", "Paging"},
		{"beside, default name", environ{"PAGERARCHIVE_URL": "https://pager.example.test"}, "https://pager.example.test", "Pager"},
		{"standalone", environ{"PAGERARCHIVE_NAME": "Paging"}, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, _, srv, _ := binaryServer(t, ctx, p.URL, c.env)
			code, b := call(t, &http.Client{}, srv.URL, "GET", "/api/v1/catalogue", "")
			if code != 200 {
				t.Fatalf("catalogue = %d %s", code, b)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(b), &got); err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string]string{"pagerarchive_url": c.url, "pagerarchive_name": c.shown} {
				v, there := got[key]
				if want == "" {
					if there {
						t.Errorf("standalone, the catalogue has %s %v", key, v)
					}
				} else if v != want {
					t.Errorf("%s = %v, want %q", key, v, want)
				}
			}
		})
	}
}
