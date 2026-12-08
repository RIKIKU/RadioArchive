package account

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/gate"
	"github.com/RIKIKU/RadioArchive/internal/store"
)

// Alias requests (SPEC.md R131-R136; issue #205, ADR 0077): a signed-in
// listener asks for a radio's alias to be added, changed or deleted, and
// follows their requests in My requests. They're the account's own, so
// they're the account's routes: the public API never sees who asks (P3).
// Asking opens nothing a listener hears: an admin reviews every request.
// A request may only name a radio listeners may be shown (R32), checked
// through the gate as the radio's page is. Logs carry IDs, kinds and
// outcomes, never an alias, a note or feedback (A32).

// RequestsPath is the account's alias requests.
const RequestsPath = AccountPath + "/alias-requests"

// AliasRequests is where requests live: RadioArchive's database
// (store.Store).
type AliasRequests interface {
	SubmitAliasRequest(ctx context.Context, by store.Person, in store.RequestInput) (int64, error)
	EditAliasRequest(ctx context.Context, by store.Person, id int64, alias, note string) error
	WithdrawAliasRequest(ctx context.Context, by store.Person, id int64) error
	MyAliasRequests(ctx context.Context, by store.Person) ([]store.AliasRequest, error)
}

// Units says whether a radio is one listeners may be shown (gate.Gate).
type Units interface {
	UnitHeard(ctx context.Context, system, unit int64) (gate.HeardUnit, bool, error)
}

// RequestSystem names a request's system.
type RequestSystem struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	Name  string `json:"name"`
}

// Request is one alias request as the account's API and the admin API
// show it. RequestedBy and ReviewedBy ("name (email)", or "deleted
// user") are the admin API's alone: a listener is never shown who
// reviewed, and knows who asked.
type Request struct {
	ID     int64         `json:"id"`
	Kind   string        `json:"kind"`
	System RequestSystem `json:"system"`
	Unit   int64         `json:"unit"`
	// Alias is the alias asked for (add and change).
	Alias *string `json:"alias"`
	// AliasWas is the radio's alias when it was asked (change, delete).
	AliasWas *string `json:"alias_was"`
	// Current is the radio's own alias now, null for no unit of its own.
	Current               *string    `json:"current"`
	Note                  *string    `json:"note"`
	Status                string     `json:"status"`
	Feedback              *string    `json:"feedback"`
	ChangedSinceRequested bool       `json:"changed_since_requested"`
	NowAliasedAs          *string    `json:"now_aliased_as"`
	RequestedBy           string     `json:"requested_by,omitempty"`
	ReviewedBy            string     `json:"reviewed_by,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
	ClosedAt              *time.Time `json:"closed_at"`
}

// PersonName is how admins see someone (as the Accounts page names them):
// "name (email)", or "deleted user" for an account since deleted.
func PersonName(name, email *string) string {
	switch {
	case name == nil || email == nil:
		return "deleted user"
	case *name == "":
		return *email
	case *email == "":
		return *name
	}
	return *name + " (" + *email + ")"
}

// RequestOf is r as it's shown; forAdmin adds who asked and who reviewed.
func RequestOf(r store.AliasRequest, forAdmin bool) Request {
	out := Request{ID: r.ID, Kind: r.Kind, System: RequestSystem{ID: r.SystemID, Label: r.SystemLabel, Name: r.SystemName},
		Unit: r.Unit, Alias: r.Alias, AliasWas: r.AliasWas, Current: r.Current, Note: r.Note, Status: r.Status, Feedback: r.Feedback,
		ChangedSinceRequested: r.ChangedSince, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ClosedAt: r.ClosedAt}
	if r.NowAliasedAs != "" {
		v := r.NowAliasedAs
		out.NowAliasedAs = &v
	}
	if forAdmin {
		out.RequestedBy = PersonName(r.RequesterName, r.RequesterEmail)
		if r.ReviewerName != nil {
			out.ReviewedBy = PersonName(r.ReviewerName, r.ReviewerEmail)
		}
	}
	return out
}

// RequestRefusal is the status a store refusal answers with.
func RequestRefusal(r *store.Refusal) int {
	switch r.Kind {
	case store.RefusedConflict:
		return http.StatusConflict
	case store.RefusedNotFound:
		return http.StatusNotFound
	}
	return http.StatusUnprocessableEntity
}

// requestsOn says whether requests are served: sign-in on, and the store
// and gate given.
func (s *Service) requestsOn() bool {
	return s.On() && s.cfg.AliasRequests != nil && s.cfg.Units != nil
}

// signedInRead admits a read of the account's own: signed in, sign-in on.
func (s *Service) signedInRead(w http.ResponseWriter, r *http.Request) (session, bool) {
	se, ok, err := s.current(w, r)
	if errors.Is(err, errBadBearer) {
		refuseBearer(w)
		return session{}, false
	}
	if err != nil {
		s.cfg.Log.Warn("account: couldn't read the session", "error", err.Error())
		writeJSON(w, http.StatusServiceUnavailable, errUnavailable)
		return session{}, false
	}
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errSignInNeeded)
		return session{}, false
	}
	return se, true
}

// requestFailed answers a store error: its refusal, or unavailable.
func (s *Service) requestFailed(w http.ResponseWriter, what string, err error) {
	var ref *store.Refusal
	if errors.As(err, &ref) {
		writeJSON(w, RequestRefusal(ref), apiError{Code: ref.Code, Message: ref.Message})
		return
	}
	s.cfg.Log.Warn("account: couldn't "+what, "error", err.Error())
	writeJSON(w, http.StatusServiceUnavailable, errUnavailable)
}

// decodeRequest reads a small JSON body, refusing unknown fields.
func decodeRequest(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{Code: "invalid_body", Message: "The request body isn't valid."})
		return false
	}
	return true
}

func requestID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

var errNoRequest = apiError{Code: "request_not_found", Message: "You have no such request."}

func (s *Service) myRequests(w http.ResponseWriter, r *http.Request) {
	se, ok := s.signedInRead(w, r)
	if !ok {
		return
	}
	rs, err := s.cfg.AliasRequests.MyAliasRequests(r.Context(), store.Person{Issuer: se.Issuer, Subject: se.Subject})
	if err != nil {
		s.requestFailed(w, "list requests", err)
		return
	}
	out := struct {
		Requests []Request `json:"requests"`
	}{Requests: make([]Request, 0, len(rs))}
	for _, x := range rs {
		out.Requests = append(out.Requests, RequestOf(x, false))
	}
	writeJSON(w, http.StatusOK, out)
}

// RequestBody is a request as it's made: kind add, change or delete, the
// radio's system and ID, the alias asked for (not for delete), and a note.
type RequestBody struct {
	Kind   string `json:"kind"`
	System int64  `json:"system"`
	Unit   int64  `json:"unit"`
	Alias  string `json:"alias"`
	Note   string `json:"note"`
}

func (s *Service) submitRequest(w http.ResponseWriter, r *http.Request) {
	se, ok := s.signedInChange(w, r)
	if !ok {
		return
	}
	var in RequestBody
	if !decodeRequest(w, r, &in) {
		return
	}
	// Only a radio listeners may be shown (R32): one heard only on hidden
	// talkgroups answers as one never heard, as its page does.
	_, heard, err := s.cfg.Units.UnitHeard(r.Context(), in.System, in.Unit)
	if err != nil {
		s.cfg.Log.Warn("account: couldn't read the unit", "error", err.Error())
		writeJSON(w, http.StatusServiceUnavailable, errUnavailable)
		return
	}
	if !heard {
		writeJSON(w, http.StatusNotFound, apiError{Code: "unit_unavailable", Message: "This unit isn't available."})
		return
	}
	id, err := s.cfg.AliasRequests.SubmitAliasRequest(r.Context(), store.Person{Issuer: se.Issuer, Subject: se.Subject},
		store.RequestInput{Kind: in.Kind, SystemID: in.System, Unit: in.Unit, Alias: in.Alias, Note: in.Note})
	if err != nil {
		s.requestFailed(w, "make a request", err)
		return
	}
	s.cfg.Log.Info("alias request made", "request", id, "kind", in.Kind)
	writeJSON(w, http.StatusCreated, struct {
		ID int64 `json:"id"`
	}{id})
}

// EditBody is a waiting request's edit: its alias (ignored for a delete)
// and note.
type EditBody struct {
	Alias string `json:"alias"`
	Note  string `json:"note"`
}

func (s *Service) editRequest(w http.ResponseWriter, r *http.Request) {
	se, ok := s.signedInChange(w, r)
	if !ok {
		return
	}
	id, ok := requestID(r)
	if !ok {
		writeJSON(w, http.StatusNotFound, errNoRequest)
		return
	}
	var in EditBody
	if !decodeRequest(w, r, &in) {
		return
	}
	if err := s.cfg.AliasRequests.EditAliasRequest(r.Context(), store.Person{Issuer: se.Issuer, Subject: se.Subject}, id, in.Alias, in.Note); err != nil {
		s.requestFailed(w, "edit a request", err)
		return
	}
	s.cfg.Log.Info("alias request edited", "request", id)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) withdrawRequest(w http.ResponseWriter, r *http.Request) {
	se, ok := s.signedInChange(w, r)
	if !ok {
		return
	}
	id, ok := requestID(r)
	if !ok {
		writeJSON(w, http.StatusNotFound, errNoRequest)
		return
	}
	if err := s.cfg.AliasRequests.WithdrawAliasRequest(r.Context(), store.Person{Issuer: se.Issuer, Subject: se.Subject}, id); err != nil {
		s.requestFailed(w, "withdraw a request", err)
		return
	}
	s.cfg.Log.Info("alias request withdrawn", "request", id)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// requestRoutes are the account's alias requests' routes, when served.
func (s *Service) requestRoutes() []Route {
	if !s.requestsOn() {
		return nil
	}
	return []Route{
		{Pattern: "GET " + RequestsPath, Handler: http.HandlerFunc(s.myRequests)},
		{Pattern: "POST " + RequestsPath, Handler: http.HandlerFunc(s.submitRequest)},
		{Pattern: "PUT " + RequestsPath + "/{id}", Handler: http.HandlerFunc(s.editRequest)},
		{Pattern: "POST " + RequestsPath + "/{id}/withdraw", Handler: http.HandlerFunc(s.withdrawRequest)},
	}
}
