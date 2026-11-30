package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Beside PagerArchive (ADR 0066): the radio's blueprint maps the boolean
// claim pagerarchive_user into the tokens of all three of its clients, and
// the radio, with PAGERARCHIVE_URL set, refuses tokens without it unless
// their account is a radio admin.

const (
	browserClient  = "radioarchive"
	appClient      = "radioarchive-android"
	appRedirect    = "io.github.rikiku.radioarchive:/oauth2redirect"
	moduleRedirect = "http://127.0.0.1:43226/"
)

// clientTokens signs b in with clientID, PKCE S256, and trades the code
// for its tokens: nil, and where it stopped, when it can't.
func (b *browser) clientTokens(clientID, redirect, secret string) (map[string]any, string) {
	v := random()
	code, stopped := b.authorizeAs(clientID, redirect, v, "S256")
	if code == "" {
		return nil, stopped
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {v}, "client_id": {clientID}}
	if secret != "" {
		form.Set("client_secret", secret)
	}
	st, out := token(form)
	if st != 200 {
		return nil, fmt.Sprintf("token %d %s", st, str(out, "error"))
	}
	return out, ""
}

// claimChecks (E8) is pagerarchive_user in the ID token and the access
// token of each client: the module's, the app's and, with its secret, the
// browser's.
func claimChecks(b *browser, want bool, appURL, browserSecret string) {
	say("\n== E8 pagerarchive_user in the ID token and the access token (ADR 0066), want %v", want)
	type c struct{ name, id, redirect, secret string }
	clients := []c{{"the module's", client, moduleRedirect, ""}, {"the app's", appClient, appRedirect, ""}}
	if browserSecret != "" && appURL != "" {
		clients = append(clients, c{"the browser's", browserClient, strings.TrimSuffix(appURL, "/") + "/auth/callback", browserSecret})
	}
	for _, cl := range clients {
		toks, stopped := b.clientTokens(cl.id, cl.redirect, cl.secret)
		if toks == nil {
			check(cl.name+" client gives tokens", false, stopped)
			continue
		}
		for _, kind := range []string{"id_token", "access_token"} {
			got, ok := claims(str(toks, kind))["pagerarchive_user"]
			check(fmt.Sprintf("%s %s says pagerarchive_user %v", cl.name, strings.ReplaceAll(kind, "_", " "), want), ok && got == want,
				fmt.Sprintf("present %v, %v", ok, got))
		}
	}
}

// radioChecks (E9) are the radio's answers, beside PagerArchive, to this
// user's app token (GET /api/v1/account) and module token (GET
// /api/v1/admin/me): as a member, a non-member or a radio admin outside
// the group.
func radioChecks(b *browser, radio, expect string) {
	say("\n== E9 the radio's answers to a %s's tokens (ADR 0066)", expect)
	want := map[string]struct {
		app, module         int
		appSays, moduleSays string
	}{
		"member":     {200, 403, `"account":{`, `"admin_required"`},
		"non-member": {401, 403, `"invalid_token"`, `"not_pagerarchive_user"`},
		"admin":      {200, 200, `"admin":true`, `"via":"module"`},
	}[expect]
	if want.app == 0 {
		check("-expect-radio is member, non-member or admin", false, expect)
		return
	}
	for _, c := range []struct {
		name, id, redirect, path string
		code                     int
		says                     string
	}{
		{"the app's token", appClient, appRedirect, "/api/v1/account", want.app, want.appSays},
		{"the module's token", client, moduleRedirect, "/api/v1/admin/me", want.module, want.moduleSays},
	} {
		toks, stopped := b.clientTokens(c.id, c.redirect, "")
		if toks == nil {
			check(c.name+": tokens", false, stopped)
			continue
		}
		req, _ := http.NewRequest("GET", strings.TrimSuffix(radio, "/")+c.path, nil)
		req.Header.Set("Authorization", "Bearer "+str(toks, "access_token"))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			check(c.name+" reaches the radio", false, err.Error())
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var shape map[string]any
		_ = json.Unmarshal(body, &shape)
		check(fmt.Sprintf("%s: GET %s = %d, saying %s", c.name, c.path, c.code, c.says), resp.StatusCode == c.code && strings.Contains(string(body), c.says),
			fmt.Sprintf("%d, keys %v", resp.StatusCode, keys(shape)))
	}
}
