// Package oidctest is a made-up OIDC provider for tests, standing in for
// Authentik as the radio's sign-in sees it (ADR 0009): discovery, keys, and
// a token endpoint that checks the client's credentials and the PKCE
// verifier against the challenge the authorization request carried. Only
// tests import it, and testing/fakeauthentik, which serves it on its own
// for the browser tests (ADR 0025).
package oidctest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// ClientID is the client the provider knows, as the blueprint names it.
const ClientID = "radioarchive"

// Provider is the made-up provider. Its ID tokens name Subject, Email and
// Name.
type Provider struct {
	// URL is where it answers, as AUTHENTIK_URL would be.
	URL                  string
	Subject, Email, Name string
	// PersonFor, if set, is who a standalone provider signs in for a
	// PersonCookie value AddPerson wasn't told of: false for nobody. The
	// browser tests make a new person this way for each test that changes
	// an account (ADR 0033). Set it before the provider serves.
	PersonFor func(key string) (Person, bool)

	srv          *httptest.Server
	key          *rsa.PrivateKey
	clientSecret string
	logf         func(format string, args ...any)

	mu        sync.Mutex
	codes     map[string]grant
	verifiers []string
	nonce     string         // when set, the ID token carries this nonce instead
	claims    map[string]any // more claims for the ID token (SetClaim)
	// unverified makes the ID tokens say the email isn't proven
	// (email_verified false); they say it is unless SetIdentity says not.
	unverified bool
	// people are the others a standalone provider signs in, by the value
	// of the browser's PersonCookie (AddPerson).
	people map[string]Person
	// The users API (ServeUsers): its token, the users it changed, those
	// it deleted, whether it's down, and the requests it took.
	usersToken string
	users      map[string]User
	deleted    map[string]bool
	usersDown  bool
	userCalls  []string
}

// User is a user as the made-up users API keeps them (ADR 0033). A user
// it hasn't been told of is an active person's (type internal).
type User struct {
	Active    bool
	Superuser bool
	// Type is Authentik's: internal, external, service_account or
	// internal_service_account.
	Type string
}

// ServeUsers answers Authentik's users API (/api/v3/core/users/{id}/: get,
// change is_active, delete) for requests with this bearer token, as the
// radio's accounts service account reaches it (ADR 0033). A switched-off
// or deleted user's sign-ins are refused at the token endpoint, as
// Authentik refuses them.
func (p *Provider) ServeUsers(token string) {
	p.mu.Lock()
	p.usersToken = token
	p.mu.Unlock()
}

// SetUser sets what the users API says of a user.
func (p *Provider) SetUser(subject string, u User) {
	p.mu.Lock()
	if p.users == nil {
		p.users = map[string]User{}
	}
	p.users[subject] = u
	delete(p.deleted, subject)
	p.mu.Unlock()
}

// UserOf is the user as the users API has them; false once deleted.
func (p *Provider) UserOf(subject string) (User, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.userOf(subject)
}

func (p *Provider) userOf(subject string) (User, bool) {
	if p.deleted[subject] {
		return User{}, false
	}
	if u, ok := p.users[subject]; ok {
		return u, true
	}
	return User{Active: true, Type: "internal"}, true
}

// SetUsersDown makes the users API answer 503, as an Authentik that can't
// be reached (or down = false, back).
func (p *Provider) SetUsersDown(down bool) {
	p.mu.Lock()
	p.usersDown = down
	p.mu.Unlock()
}

// UserCalls are the users API's requests that reached it, as "METHOD id",
// oldest first.
func (p *Provider) UserCalls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.userCalls...)
}

// serveUsers is the users API's handler.
func (p *Provider) serveUsers(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.usersToken == "" {
		http.NotFound(w, r)
		return
	}
	if p.usersDown {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+p.usersToken {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"Authentication credentials were not provided."}`))
		return
	}
	id := r.PathValue("id")
	p.userCalls = append(p.userCalls, r.Method+" "+id)
	u, ok := p.userOf(id)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"No User matches the given query."}`))
		return
	}
	switch r.Method {
	case http.MethodPatch:
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		active, isBool := in["is_active"].(bool)
		if len(in) != 1 || !isBool {
			http.Error(w, "only is_active", http.StatusBadRequest)
			return
		}
		u.Active = active
		if p.users == nil {
			p.users = map[string]User{}
		}
		p.users[id] = u
	case http.MethodDelete:
		if p.deleted == nil {
			p.deleted = map[string]bool{}
		}
		p.deleted[id] = true
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"pk": id, "is_active": u.Active, "is_superuser": u.Superuser, "type": u.Type})
}

// Person is someone a standalone provider can sign in besides its own
// Subject, with their address proven.
type Person struct{ Subject, Email, Name string }

// PersonCookie names, on the provider's own /authorize, which of its
// AddPerson people a browser signs in as. A browser without it signs in as
// the provider's Subject.
const PersonCookie = "fakeauthentik_person"

// AddPerson lets a standalone provider sign in p too: a browser whose
// PersonCookie is key signs in as p. Each browser chooses its own, so
// tests running side by side don't change each other's sign-ins.
func (p *Provider) AddPerson(key string, person Person) {
	p.mu.Lock()
	if p.people == nil {
		p.people = map[string]Person{}
	}
	p.people[key] = person
	p.mu.Unlock()
}

// SetIdentity makes the next sign-ins someone else's, as another person
// signing in to Authentik would be, with their email proven or not.
func (p *Provider) SetIdentity(subject, email, name string, verified bool) {
	p.mu.Lock()
	p.Subject, p.Email, p.Name, p.unverified = subject, email, name, !verified
	p.mu.Unlock()
}

type grant struct {
	challenge, nonce string
	person           *Person // someone else than Subject (AddPerson)
}

// New starts a provider for ClientID with clientSecret, closed when the
// test ends.
func New(t testing.TB, clientSecret, subject, email, name string) *Provider {
	t.Helper()
	p, mux, err := build(clientSecret, subject, email, name, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	p.URL = p.srv.URL
	return p
}

// Standalone is the provider answering at url, outside a test: its
// GET /authorize grants every request at once, as Authentik does for
// someone already signed in, and sends the browser back to the client. It
// is for testing/fakeauthentik, which the browser tests sign in through.
func Standalone(url, clientSecret, subject, email, name string, logf func(format string, args ...any)) (*Provider, http.Handler, error) {
	p, mux, err := build(clientSecret, subject, email, name, logf)
	if err != nil {
		return nil, nil, err
	}
	p.URL = url
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		back, err := urlParse(q.Get("redirect_uri"))
		if err != nil || q.Get("client_id") != ClientID || q.Get("response_type") != "code" {
			http.Error(w, "not this client's authorization request", http.StatusBadRequest)
			return
		}
		code, state, err := p.grant(q)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if c, err := r.Cookie(PersonCookie); err == nil {
			p.mu.Lock()
			who, ok := p.people[c.Value]
			if !ok && p.PersonFor != nil {
				who, ok = p.PersonFor(c.Value)
			}
			if ok {
				g := p.codes[code]
				g.person = &who
				p.codes[code] = g
			}
			p.mu.Unlock()
			if !ok {
				http.Error(w, "no such person", http.StatusBadRequest)
				return
			}
		}
		bq := back.Query()
		bq.Set("code", code)
		bq.Set("state", state)
		back.RawQuery = bq.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound)
	})
	mux.HandleFunc("GET /end-session", func(w http.ResponseWriter, r *http.Request) {
		if to := r.URL.Query().Get("post_logout_redirect_uri"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return p, mux, nil
}

func urlParse(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("not an absolute URL")
	}
	return u, nil
}

// build is the provider and its endpoints, at p.URL once it's set.
func build(clientSecret, subject, email, name string, logf func(format string, args ...any)) (*Provider, *http.ServeMux, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, err
	}
	p := &Provider{Subject: subject, Email: email, Name: name, key: key, clientSecret: clientSecret, codes: map[string]grant{}, logf: logf}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /application/o/"+ClientID+"/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": p.Issuer(), "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token",
			"jwks_uri": p.URL + "/jwks", "end_session_endpoint": p.URL + "/end-session",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	// The PowerShell module's own client (ADR 0028): another application,
	// so another issuer, with the same keys, as on one Authentik.
	mux.HandleFunc("GET /application/o/"+ModuleClientID+"/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": p.ModuleIssuer(), "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token",
			"jwks_uri": p.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	// The Android app's own client (ADR 0052): a third application.
	mux.HandleFunc("GET /application/o/"+AppClientID+"/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": p.AppIssuer(), "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token",
			"jwks_uri": p.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	for _, m := range []string{"GET", "PATCH", "DELETE"} {
		mux.HandleFunc(m+" /api/v3/core/users/{id}/{$}", p.serveUsers)
	}
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.mu.Lock()
		g, ok := p.codes[r.Form.Get("code")]
		delete(p.codes, r.Form.Get("code"))
		v := r.Form.Get("code_verifier")
		p.verifiers = append(p.verifiers, v)
		nonce := g.nonce
		if p.nonce != "" {
			nonce = p.nonce
		}
		sub, email, name, verified := p.Subject, p.Email, p.Name, !p.unverified
		if g.person != nil {
			sub, email, name, verified = g.person.Subject, g.person.Email, g.person.Name, true
		}
		// Authentik signs in no switched-off or deleted user.
		if u, there := p.userOf(sub); !there || !u.Active {
			ok = false
		}
		idClaims := map[string]any{}
		for k, v := range p.claims {
			idClaims[k] = v
		}
		p.mu.Unlock()
		sum := sha256.Sum256([]byte(v))
		id, secret, _ := r.BasicAuth()
		if id == "" { // the client's credentials in the form instead
			id, secret = r.Form.Get("client_id"), r.Form.Get("client_secret")
		}
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge || id != ClientID || secret != p.clientSecret {
			p.logf("token request refused: code known %v, challenge %v, client %v", ok,
				base64.RawURLEncoding.EncodeToString(sum[:]) == g.challenge, id == ClientID && secret == p.clientSecret)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "k"))
		if err != nil {
			p.logf("signer: %v", err)
			http.Error(w, "signer", http.StatusInternalServerError)
			return
		}
		for k, v := range map[string]any{
			"iss": p.Issuer(), "aud": ClientID, "sub": sub, "nonce": nonce, "email": email, "name": name, "email_verified": verified,
			"sid": SessionIDOf(r.Form.Get("code")),
			"iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix(),
		} {
			idClaims[k] = v
		}
		raw, err := jwt.Signed(signer).Claims(idClaims).Serialize()
		if err != nil {
			p.logf("sign: %v", err)
			http.Error(w, "sign", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 300, "id_token": raw})
	})
	return p, mux, nil
}

// Issuer is the provider's issuer, as Authentik names an application's.
func (p *Provider) Issuer() string { return p.URL + "/application/o/" + ClientID + "/" }

// ModuleClientID is the PowerShell module's client, as the blueprint
// names it (ADR 0028).
const ModuleClientID = "radioarchive-powershell"

// ModuleIssuer is the module application's issuer.
func (p *Provider) ModuleIssuer() string { return p.URL + "/application/o/" + ModuleClientID + "/" }

// ModuleAccessToken is an access token of the module's client for subject,
// as Authentik issues one, with claims changed or (nil) removed by edit,
// signed with the provider's key, or with another key when otherKey.
func (p *Provider) ModuleAccessToken(t testing.TB, subject string, edit map[string]any, otherKey bool) string {
	t.Helper()
	return p.accessToken(t, p.ModuleIssuer(), ModuleClientID, subject, edit, otherKey)
}

// AppClientID is the Android app's client, as the blueprint names it (ADR
// 0052).
const AppClientID = "radioarchive-android"

// AppIssuer is the app application's issuer.
func (p *Provider) AppIssuer() string { return p.URL + "/application/o/" + AppClientID + "/" }

// AppAccessToken is an access token of the app's client for subject, with
// the name and email Authentik puts in one, edited as ModuleAccessToken's.
func (p *Provider) AppAccessToken(t testing.TB, subject string, edit map[string]any, otherKey bool) string {
	t.Helper()
	e := map[string]any{"email": p.Email, "name": p.Name, "email_verified": true}
	for k, v := range edit {
		e[k] = v
	}
	return p.accessToken(t, p.AppIssuer(), AppClientID, subject, e, otherKey)
}

func (p *Provider) accessToken(t testing.TB, issuer, client, subject string, edit map[string]any, otherKey bool) string {
	t.Helper()
	now := time.Now()
	claims := map[string]any{
		"iss": issuer, "aud": client, "azp": client, "sub": subject,
		"scope": "openid email profile offline_access", "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"jti": "made-up-jti",
	}
	for k, v := range edit {
		if v == nil {
			delete(claims, k)
		} else {
			claims[k] = v
		}
	}
	key := p.key
	if otherKey {
		var err error
		if key, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
			t.Fatal(err)
		}
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "k"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// IDToken is an ID token of the browser's client for subject, as the
// token endpoint gives one: no scope and no azp.
func (p *Provider) IDToken(t testing.TB, subject, audience, issuer string) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: p.key}, (&jose.SignerOptions{}).WithHeader("kid", "k"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(map[string]any{
		"iss": issuer, "aud": audience, "sub": subject, "email": p.Email,
		"iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix(),
	}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Grant answers an authorization request as Authentik would after the
// person signed in: a code for its challenge and nonce, and the state to
// send back with it.
func (p *Provider) Grant(t testing.TB, authURL string) (code, state string) {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	code, state, err = p.grant(u.Query())
	if err != nil {
		t.Fatalf("%v: %s", err, authURL)
	}
	return code, state
}

func (p *Provider) grant(q url.Values) (code, state string, err error) {
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("nonce") == "" || len(q.Get("state")) < 8 {
		return "", "", errors.New("the authorization request has no PKCE S256 challenge, nonce or state")
	}
	code = "code-" + q.Get("state")[:8]
	p.mu.Lock()
	p.codes[code] = grant{challenge: q.Get("code_challenge"), nonce: q.Get("nonce")}
	p.mu.Unlock()
	return code, q.Get("state"), nil
}

// Verifiers are the PKCE verifiers token requests have sent.
func (p *Provider) Verifiers() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.verifiers...)
}

// SetClaim makes the ID tokens carry claim name with value v, or, for v
// nil, not carry it, as a blueprint's mapping would (ADR 0066's
// pagerarchive_user).
func (p *Provider) SetClaim(name string, v any) {
	p.mu.Lock()
	if p.claims == nil {
		p.claims = map[string]any{}
	}
	if v == nil {
		delete(p.claims, name)
	} else {
		p.claims[name] = v
	}
	p.mu.Unlock()
}

// SetNonce makes the ID tokens carry nonce instead of the one asked for.
func (p *Provider) SetNonce(nonce string) {
	p.mu.Lock()
	p.nonce = nonce
	p.mu.Unlock()
}

// SessionIDOf is the sid the ID token for code carries: a made-up Authentik
// session for each sign-in.
func SessionIDOf(code string) string { return "sid-" + code }

// LogoutToken is a back-channel logout token of the browser's client, as
// Authentik sends one (ADR 0066): iss, aud, sub, sid, iat, exp, jti and the
// back-channel logout event, typed logout+jwt, with claims changed or (nil)
// removed by edit, signed with the provider's key, or another when
// otherKey.
func (p *Provider) LogoutToken(t testing.TB, subject, sid string, edit map[string]any, otherKey bool) string {
	t.Helper()
	now := time.Now()
	claims := map[string]any{
		"iss": p.Issuer(), "aud": ClientID, "sub": subject, "sid": sid,
		"iat": now.Unix(), "exp": now.Add(2 * time.Minute).Unix(), "jti": "made-up-logout-jti",
		"events": map[string]any{"http://schemas.openid.net/event/backchannel-logout": map[string]any{}},
	}
	for k, v := range edit {
		if v == nil {
			delete(claims, k)
		} else {
			claims[k] = v
		}
	}
	key := p.key
	if otherKey {
		var err error
		if key, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
			t.Fatal(err)
		}
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithHeader("kid", "k").WithType("logout+jwt"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
