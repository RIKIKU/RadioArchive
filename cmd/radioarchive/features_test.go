package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/oidcclient/oidctest"
)

// Features being tried out, through the binary with a real sign-in (SPEC.md
// R143-R143g, A75-A77; ADR 0082): Play on a speaker at Off, Admins, Chosen
// testers and Everyone, for an admin, a tester, a listener who isn't one
// and someone signed out: what the account says, the speaker's link, and
// the stream.

// answer is a response as a listener would see it: its status, the headers
// that tell routes apart, and its body.
type answer struct {
	code   int
	header string
	body   string
}

func answerOf(t *testing.T, c *http.Client, base, method, path string) answer {
	t.Helper()
	r, _ := http.NewRequest(method, base+path, nil)
	r.Header.Set("Origin", base)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	h := resp.Header.Clone()
	h.Del("Date")
	var keys []string
	for k, v := range h {
		keys = append(keys, k+": "+strings.Join(v, ","))
	}
	slices.Sort(keys)
	return answer{resp.StatusCode, strings.Join(keys, "\n"), string(b)}
}

// featuresOf is what GET /api/v1/account says is open to the browser.
func featuresOf(t *testing.T, c *http.Client, base string) []string {
	t.Helper()
	code, body := call(t, c, base, "GET", "/api/v1/account", "")
	var st struct {
		Features []string `json:"features"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &st) != nil || st.Features == nil {
		t.Fatalf("account = %d %s", code, body)
	}
	return st.Features
}

// speakerLink is the browser's token for a speaker's link: "" with none
// needed, and false when the route answered as one that doesn't exist.
func speakerLink(t *testing.T, c *http.Client, base string) (string, bool) {
	t.Helper()
	code, body := call(t, c, base, "GET", "/api/v1/account/speaker-link", "")
	if code == 404 {
		return "", false
	}
	var l struct {
		Token   *string    `json:"token"`
		Expires *time.Time `json:"expires_at"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &l) != nil {
		t.Fatalf("speaker link = %d %s", code, body)
	}
	if l.Token == nil {
		if l.Expires != nil {
			t.Errorf("a link with no token expires: %s", body)
		}
		return "", true
	}
	if l.Expires == nil || l.Expires.Before(time.Now().Add(6*24*time.Hour)) || l.Expires.After(time.Now().Add(7*24*time.Hour+time.Minute)) {
		t.Errorf("a token expiring at %v, not in 7 days", l.Expires)
	}
	return *l.Token, true
}

const streamSet = "/api/v1/stream.mp3?set=1001"

func streamPath(token string) string {
	if token == "" {
		return streamSet
	}
	return streamSet + "&token=" + url.QueryEscape(token)
}

// TestIntegrationFeaturesSpeaker is A75 and A76 at the API.
func TestIntegrationFeaturesSpeaker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := oidctest.New(t, p4ClientSecret, "1", initialAdmin, "Made Up")
	p.ServeUsers(accountsToken)
	st, logs, srv, _ := binaryServer(t, ctx, p.URL, environ{"INITIAL_ADMIN_EMAIL": initialAdmin, "AUTHENTIK_API_TOKEN": accountsToken,
		"LIMIT_STREAMS_PER_CLIENT": "100", "LIMIT_STREAMS_TOTAL": "100"})
	admin, _ := signInAs(t, p, srv.URL, "1", initialAdmin, true)
	tester, _ := signInAs(t, p, srv.URL, "2", "tester@example.test", true)
	other, _ := signInAs(t, p, srv.URL, "3", "other@example.test", true)
	if !isAdmin(t, admin, srv.URL) {
		t.Fatal("not an admin")
	}
	base := srv.URL
	anon := noRedirects

	// What a route that doesn't exist answers, for each kind of route.
	noAccountRoute := answerOf(t, anon, base, "GET", "/api/v1/account/no-such-route")
	noPublicRoute := answerOf(t, anon, base, "GET", "/api/v1/no-such-route.mp3?set=1001")
	noPublicHead := answerOf(t, anon, base, "HEAD", "/api/v1/no-such-route.mp3?set=1001")
	if noAccountRoute.code != 404 || noPublicRoute.code != 404 {
		t.Fatalf("no such route: %+v, %+v", noAccountRoute, noPublicRoute)
	}
	hidden := func(who string, c *http.Client, token string) {
		t.Helper()
		if got := answerOf(t, c, base, "GET", "/api/v1/account/speaker-link"); got != noAccountRoute {
			t.Errorf("%s: the speaker's link answered %+v, not as a route that doesn't exist (%+v)", who, got, noAccountRoute)
		}
		if got := answerOf(t, c, base, "GET", streamPath(token)); got != noPublicRoute {
			t.Errorf("%s: the stream answered %+v, not as a route that doesn't exist (%+v)", who, got, noPublicRoute)
		}
		if got := answerOf(t, c, base, "HEAD", streamPath(token)); got != noPublicHead {
			t.Errorf("%s: the stream's HEAD answered %+v, not as a route that doesn't exist", who, got)
		}
	}
	plays := func(who, token string) {
		t.Helper()
		got := answerOf(t, anon, base, "HEAD", streamPath(token))
		if got.code != 200 || !strings.Contains(got.header, "Content-Type: audio/mpeg") {
			t.Errorf("%s: the stream, with no cookie, = %+v, want 200 audio/mpeg", who, got)
		}
	}
	refused := func(who, token string) {
		t.Helper()
		if got := answerOf(t, anon, base, "GET", streamPath(token)); got != noPublicRoute {
			t.Errorf("%s: the stream answered %+v, not as a route that doesn't exist", who, got)
		}
	}
	open := func(who string, c *http.Client, want bool) {
		t.Helper()
		if got := slices.Contains(featuresOf(t, c, base), "speaker"); got != want {
			t.Errorf("%s: the account names the speaker %v, want %v", who, got, want)
		}
	}
	set := func(access string) {
		t.Helper()
		if code, b := call(t, admin, base, "PUT", "/api/v1/admin/features/speaker", `{"access":"`+access+`"}`); code != 200 {
			t.Fatalf("set %s = %d %s", access, code, b)
		}
	}

	// It starts at Chosen testers, with nobody chosen: admins only.
	open("the admin", admin, true)
	open("a listener", tester, false)
	open("signed out", anon, false)
	adminToken, ok := speakerLink(t, admin, base)
	if !ok || adminToken == "" {
		t.Fatalf("the admin's link: %q %v", adminToken, ok)
	}
	plays("the admin's link", adminToken)
	hidden("a listener", tester, "")
	hidden("signed out", anon, "")
	refused("a token changed by one character", tamper(adminToken))
	refused("half a token", adminToken[:len(adminToken)/2])

	// Chosen: the tester has it, the other listener doesn't.
	if code, b := call(t, admin, base, "PUT", "/api/v1/admin/features/speaker/testers/2", ""); code != 200 || !strings.Contains(b, `"id":"2"`) {
		t.Fatalf("add tester = %d %s", code, b)
	}
	open("a tester", tester, true)
	open("another listener", other, false)
	testerToken, ok := speakerLink(t, tester, base)
	if !ok || testerToken == "" {
		t.Fatal("no link for the tester")
	}
	plays("the tester's link", testerToken)
	hidden("another listener", other, "")
	refused("someone else with no token", "")

	// A speaker playing the tester's link isn't cut off when they're taken
	// off; the link opens nothing from then.
	sctx, stop := context.WithCancel(ctx)
	req, _ := http.NewRequestWithContext(sctx, "GET", base+streamPath(testerToken), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("the tester's stream: %v %v", resp, err)
	}
	buf := make([]byte, 4096)
	if _, err := io.ReadFull(resp.Body, buf[:1024]); err != nil {
		t.Fatal(err)
	}
	if code, b := call(t, admin, base, "DELETE", "/api/v1/admin/features/speaker/testers/2", ""); code != 200 || strings.Contains(b, `"id":"2"`) {
		t.Fatalf("remove tester = %d %s", code, b)
	}
	time.Sleep(500 * time.Millisecond)
	if n, err := io.ReadAtLeast(resp.Body, buf, 1000); err != nil {
		t.Errorf("the playing stream stopped once its tester was taken off: %d bytes, %v", n, err)
	}
	stop()
	resp.Body.Close()
	open("a tester taken off", tester, false)
	refused("a link of a tester taken off", testerToken)
	hidden("a tester taken off", tester, "")

	// Admins: the admin's link plays; a listener has nothing.
	set("admins")
	open("the admin, at Admins", admin, true)
	plays("the admin's link, at Admins", adminToken)
	hidden("a listener, at Admins", other, "")

	// An admin made a listener stops counting at once: their link too.
	if code, _ := call(t, admin, base, "PATCH", "/api/v1/admin/accounts/3", `{"role":"admin"}`); code != 200 {
		t.Fatal("promote")
	}
	otherToken, ok := speakerLink(t, other, base)
	if !ok || otherToken == "" {
		t.Fatal("no link for a second admin")
	}
	plays("a second admin's link", otherToken)
	if code, _ := call(t, admin, base, "PATCH", "/api/v1/admin/accounts/3", `{"role":"listener"}`); code != 200 {
		t.Fatal("demote")
	}
	refused("the link of an admin made a listener", otherToken)
	open("an admin made a listener", other, false)

	// Off: nobody, admins included.
	set("off")
	open("the admin, at Off", admin, false)
	hidden("the admin, at Off", admin, adminToken)

	// Everyone: everyone, signed in or not, and no link needs a token.
	set("everyone")
	for who, c := range map[string]*http.Client{"the admin": admin, "a listener": other, "signed out": anon} {
		open(who+", at Everyone", c, true)
		if tok, ok := speakerLink(t, c, base); !ok || tok != "" {
			t.Errorf("%s, at Everyone: link %q %v, want one with no token", who, tok, ok)
		}
	}
	plays("no token, at Everyone", "")
	plays("a tester taken off, at Everyone", testerToken)

	// A tester disabled drops out, and isn't one again when enabled; one
	// deleted goes.
	set("testers")
	if code, _ := call(t, admin, base, "PUT", "/api/v1/admin/features/speaker/testers/2", ""); code != 200 {
		t.Fatal("add tester again")
	}
	testerToken, _ = speakerLink(t, tester, base)
	if _, err := st.Pool.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE subject = '2'`); err != nil {
		t.Fatal(err)
	}
	refused("a disabled tester's link", testerToken)
	if _, err := st.Pool.Exec(ctx, `UPDATE accounts SET status = 'active' WHERE subject = '2'`); err != nil {
		t.Fatal(err)
	}
	refused("an enabled tester's link", testerToken)
	open("a tester disabled and enabled", tester, false)
	if code, b := call(t, admin, base, "PUT", "/api/v1/admin/features/speaker/testers/3", ""); code != 200 {
		t.Fatalf("add 3 = %d %s", code, b)
	}
	if code, b := call(t, admin, base, "DELETE", "/api/v1/admin/accounts/3", ""); code != 200 {
		t.Fatalf("delete 3 = %d %s", code, b)
	}
	var left int
	if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM feature_testers`).Scan(&left); err != nil || left != 0 {
		t.Errorf("testers left after one was disabled and one deleted: %d, %v", left, err)
	}
	// Only an active account can be chosen.
	for _, who := range []string{"3", "nobody"} {
		if code, b := call(t, admin, base, "PUT", "/api/v1/admin/features/speaker/testers/"+who, ""); code != 422 {
			t.Errorf("choose %s = %d %s, want 422", who, code, b)
		}
	}
	// A feature that isn't declared is a route that doesn't exist, even to
	// an admin; a choice that isn't one is refused.
	if code, _ := call(t, admin, base, "PUT", "/api/v1/admin/features/rosters", `{"access":"everyone"}`); code != 404 {
		t.Errorf("an undeclared feature = %d, want 404", code)
	}
	if code, b := call(t, admin, base, "PUT", "/api/v1/admin/features/speaker", `{"access":"most"}`); code != 422 {
		t.Errorf("no such choice = %d %s, want 422", code, b)
	}
	// A listener is refused the Features page, as every admin page.
	if code, _ := call(t, tester, base, "GET", "/api/v1/admin/features", ""); code != 403 {
		t.Errorf("a listener's Features page = %d, want 403", code)
	}

	// The token is never in a log line.
	for _, tok := range []string{adminToken, testerToken, otherToken} {
		if strings.Contains(logs.String(), tok) {
			t.Errorf("a log line holds a speaker's token")
		}
	}
}

// TestIntegrationFeaturesUnreadable is A77: with the setting unreadable,
// the speaker is off for everyone, admins included, the Features page says
// it can't read them, and the rest of the radio carries on; readable
// again, it's as it was.
func TestIntegrationFeaturesUnreadable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := oidctest.New(t, p4ClientSecret, "1", initialAdmin, "Made Up")
	st, _, srv, _ := binaryServer(t, ctx, p.URL, environ{"INITIAL_ADMIN_EMAIL": initialAdmin})
	admin, _ := signInAs(t, p, srv.URL, "1", initialAdmin, true)
	base := srv.URL
	if code, _ := call(t, admin, base, "PUT", "/api/v1/admin/features/speaker", `{"access":"everyone"}`); code != 200 {
		t.Fatal("set everyone")
	}
	if _, err := st.Pool.Exec(ctx, `ALTER TABLE feature_access RENAME TO feature_access_away`); err != nil {
		t.Fatal(err)
	}
	if got := featuresOf(t, admin, base); len(got) != 0 {
		t.Errorf("unreadable, the admin's account names %q", got)
	}
	if got := featuresOf(t, noRedirects, base); len(got) != 0 {
		t.Errorf("unreadable, signed out, the account names %q", got)
	}
	if got := answerOf(t, noRedirects, base, "GET", streamSet); got.code != 404 {
		t.Errorf("unreadable, the stream = %+v, want 404", got)
	}
	if code, b := call(t, admin, base, "GET", "/api/v1/admin/features", ""); code != 500 || !strings.Contains(b, "features_unavailable") {
		t.Errorf("unreadable, the Features page = %d %s", code, b)
	}
	for _, path := range []string{"/api/v1/catalogue", "/api/v1/account", "/healthz", "/api/v1/admin/systems"} {
		if code, b := call(t, admin, base, "GET", path, ""); code != 200 {
			t.Errorf("unreadable, %s = %d %s", path, code, b)
		}
	}
	if _, err := st.Pool.Exec(ctx, `ALTER TABLE feature_access_away RENAME TO feature_access`); err != nil {
		t.Fatal(err)
	}
	if got := featuresOf(t, noRedirects, base); !slices.Equal(got, []string{"speaker"}) {
		t.Errorf("readable again, signed out, the account names %q", got)
	}
}

// tamper changes one character of a token in its middle, where every bit
// counts.
func tamper(token string) string {
	b := []byte(token)
	i := len(b) / 2
	if b[i] == 'A' {
		b[i] = 'B'
	} else {
		b[i] = 'A'
	}
	return string(b)
}
