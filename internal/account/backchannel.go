package account

import (
	"errors"
	"net/http"

	"github.com/RIKIKU/RadioArchive/internal/oidcclient"
)

// maxLogoutBody is the most a back-channel logout request may send: a form
// with one signed token, which Authentik keeps to about a kilobyte.
const maxLogoutBody = 16 << 10

// logoutError is a refused logout token's answer, as OpenID Connect
// Back-Channel Logout 1.0 (section 2.8) and OAuth 2.0 word one.
type logoutError struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

// backchannelLogout is the browser provider's back-channel logout endpoint
// (R103, R107; ADR 0066). Authentik posts a logout token here when one of
// its sessions ends: a sign-out from either app, a session an admin
// revoked, a user switched off. A token naming the account and its
// Authentik session ends the radio's sessions from that Authentik session;
// one naming the account alone ends all the account's sessions; one naming
// a session alone ends nothing, since a bare sid can't be tied to an
// account. Each browser is signed out at its next request. Live listening
// is public and has no session, so no socket is closed.
//
// It's server to server: no cookie is read, and there's no same-origin
// check. It answers 200, 400 invalid_request with the rule the token broke
// (fixed text, logged too), 503 when Authentik's keys can't be fetched to
// check the token, or 500 when the sessions couldn't be ended. Never
// cached. Nothing about the request is logged but the account's ID.
func (s *Service) backchannelLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	refuse := func(why string) {
		s.cfg.Log.Warn("back-channel logout refused", "reason", why)
		writeJSON(w, http.StatusBadRequest, logoutError{Code: "invalid_request", Description: why})
	}
	if !s.On() {
		refuse("sign-in isn't set up")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoutBody)
	if err := r.ParseForm(); err != nil {
		refuse("not a form of at most 16 KiB")
		return
	}
	tok, err := s.cfg.OIDC.VerifyLogoutToken(r.Context(), r.PostForm.Get("logout_token"))
	var refused *oidcclient.LogoutRefusal
	switch {
	case errors.As(err, &refused):
		refuse(refused.Reason)
		return
	case err != nil:
		s.cfg.Log.Warn("back-channel logout: Authentik couldn't be reached to check the token", "error", err.Error())
		writeJSON(w, http.StatusServiceUnavailable, logoutError{Code: "temporarily_unavailable", Description: "Authentik couldn't be reached to check the token"})
		return
	}
	if tok.Subject == "" {
		s.cfg.Log.Info("back-channel logout: a session alone, which ends nothing")
		w.WriteHeader(http.StatusOK)
		return
	}
	n, err := s.cfg.Sessions.EndAuthentikSession(r.Context(), s.cfg.OIDC.Issuer, tok.Subject, tok.SessionID)
	if err != nil {
		s.cfg.Log.Warn("back-channel logout: couldn't end the sessions", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, logoutError{Code: "server_error", Description: "couldn't end the sessions"})
		return
	}
	s.cfg.Log.Info("back-channel logout: sessions ended", "account", tok.Subject, "sessions_ended", n, "by_session", tok.SessionID != "")
	w.WriteHeader(http.StatusOK)
}
