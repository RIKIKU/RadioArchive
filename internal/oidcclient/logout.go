package oidcclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
)

// LogoutEvent is the events claim's member that makes a JWT a logout token
// (OpenID Connect Back-Channel Logout 1.0, section 2.4).
const LogoutEvent = "http://schemas.openid.net/event/backchannel-logout"

// Logout is what a valid logout token names: the account (Subject) and the
// Authentik session (SessionID), at least one of them.
type Logout struct {
	Subject   string
	SessionID string
}

// ErrUnavailable is Authentik's discovery document or signing keys not
// being reachable, so a logout token can't be checked either way.
var ErrUnavailable = errors.New("oidc: Authentik couldn't be reached")

// LogoutRefusal is a logout token that doesn't check out. Reason is fixed
// text naming the rule it broke, safe to log and to answer with: never a
// claim's value.
type LogoutRefusal struct{ Reason string }

func (e *LogoutRefusal) Error() string { return "oidc: logout token refused: " + e.Reason }

func refuse(reason string) error { return &LogoutRefusal{Reason: reason} }

// VerifyLogoutToken checks a back-channel logout token as section 2.6 of
// the specification says, and as PagerArchive's endpoint does (ADR 0066):
// signed by the provider's key with an algorithm it uses, issued by it
// (iss) for this client (aud), not expired (exp), with an issue time (iat),
// an events claim holding the back-channel logout event as a JSON object,
// a sub or a sid or both, and no nonce, which keeps an ID token from
// passing as one. The browser client's ID token verifier checks the
// signature, iss, aud and exp; the rest is checked here. It returns
// ErrUnavailable when Authentik can't be reached, or a *LogoutRefusal.
//
// There's no replay check: ending sessions that have already ended changes
// nothing, and the token is short-lived.
func (c *Client) VerifyLogoutToken(ctx context.Context, raw string) (Logout, error) {
	_, verifier, err := c.setup()
	if err != nil {
		return Logout{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if raw == "" {
		return Logout{}, refuse("no logout_token")
	}
	tok, err := verifier.Verify(c.ctx(ctx), raw)
	if err != nil {
		return Logout{}, verifyRefusal(err)
	}
	var claims map[string]json.RawMessage
	if err := tok.Claims(&claims); err != nil {
		return Logout{}, refuse("unreadable claims")
	}
	if _, ok := claims["nonce"]; ok {
		return Logout{}, refuse("it has a nonce: an ID token, not a logout token")
	}
	if tok.IssuedAt.IsZero() {
		return Logout{}, refuse("no iat")
	}
	var events map[string]json.RawMessage
	if err := json.Unmarshal(claims["events"], &events); err != nil || events == nil {
		return Logout{}, refuse("no events claim, or not an object")
	}
	ev, ok := events[LogoutEvent]
	if !ok || !bytes.HasPrefix(bytes.TrimSpace(ev), []byte("{")) {
		return Logout{}, refuse("its events claim has no back-channel logout event object")
	}
	var sid string
	if v, ok := claims["sid"]; ok {
		if json.Unmarshal(v, &sid) != nil {
			return Logout{}, refuse("sid isn't a string")
		}
	}
	if tok.Subject == "" && sid == "" {
		return Logout{}, refuse("neither sub nor sid")
	}
	return Logout{Subject: tok.Subject, SessionID: sid}, nil
}

// verifyRefusal names the rule go-oidc's verifier found broken, in fixed
// text. Fetching the provider's keys failing is ErrUnavailable: the token
// may be fine.
func verifyRefusal(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "fetching keys"):
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	case errors.As(err, new(*oidc.TokenExpiredError)):
		return refuse("expired")
	case strings.Contains(msg, "id token issued by a different provider"):
		return refuse("wrong iss")
	case strings.Contains(msg, "expected audience"):
		return refuse("wrong aud")
	case strings.Contains(msg, "malformed jwt"):
		return refuse("not a JWT")
	case strings.Contains(msg, "signature"), strings.Contains(msg, "not signed"):
		return refuse("bad signature")
	default:
		return refuse("the token didn't verify")
	}
}
