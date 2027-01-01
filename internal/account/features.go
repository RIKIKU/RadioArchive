package account

import (
	"errors"
	"net/http"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/features"
)

// Features being tried out (R143; ADR 0082), as the account sees them: the
// keys open to the listener are in GET /api/v1/account, and a speaker's
// link comes from here.

// SpeakerLinkPath gives the token a speaker's link carries while Play on a
// speaker isn't for everyone (ADR 0082).
const SpeakerLinkPath = AccountPath + "/speaker-link"

// SpeakerLink is GET SpeakerLinkPath's answer: the token for the stream's
// link (features.LinkParam) and when it stops working, or no token while
// the stream is for everyone and its link needs none.
type SpeakerLink struct {
	Token   *string    `json:"token"`
	Expires *time.Time `json:"expires_at,omitempty"`
}

// who is the session's listener, as the features see them.
func (se session) who() features.Who {
	return features.Who{Issuer: se.Issuer, Subject: se.Subject, Admin: se.Admin}
}

// speakerLink gives a listener Play on a speaker is open to the token for
// their speaker's link. To anyone else it answers exactly as a route that
// doesn't exist (R143b). The token is never logged.
func (s *Service) speakerLink(w http.ResponseWriter, r *http.Request) {
	var who features.Who
	se, ok, err := s.current(w, r)
	switch {
	case errors.Is(err, errBadBearer):
		refuseBearer(w)
		return
	case err != nil:
		s.cfg.Log.Warn("account: couldn't read the session", "error", err.Error())
		writeJSON(w, http.StatusServiceUnavailable, errUnavailable)
		return
	case ok:
		who = se.who()
	}
	token, expires, open := s.cfg.Features.LinkFor(r.Context(), features.Speaker, who)
	if !open {
		http.NotFound(w, r)
		return
	}
	if token == "" {
		writeJSON(w, http.StatusOK, SpeakerLink{})
		return
	}
	writeJSON(w, http.StatusOK, SpeakerLink{Token: &token, Expires: &expires})
}
