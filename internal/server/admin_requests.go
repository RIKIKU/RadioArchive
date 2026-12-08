package server

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/account"
	"github.com/RIKIKU/RadioArchive/internal/store"
)

// Alias requests' review (SPEC.md R135, R136; issue #205, ADR 0077), as
// PagerArchive's M6 has it: admins see the waiting requests, oldest first,
// each with the radio's alias now beside the one asked for, and approve
// one, which applies it exactly as it was made and is audited (R54), or
// reject it with feedback. Admins can't edit a request. A radio's history
// is the admin API's alone, as it names people. Logs carry IDs and
// outcomes, never an alias, a note or feedback (A32).

// AdminRequests is the review's answer: the requests.
type AdminRequests struct {
	Requests []account.Request `json:"requests"`
}

func requestsOut(rs []store.AliasRequest) AdminRequests {
	out := AdminRequests{Requests: make([]account.Request, 0, len(rs))}
	for _, r := range rs {
		out.Requests = append(out.Requests, account.RequestOf(r, true))
	}
	return out
}

// storeRefusal answers a store refusal as the admin API does.
func storeRefusal(err error) error {
	var ref *store.Refusal
	if errors.As(err, &ref) {
		return refuseAdmin(account.RequestRefusal(ref), ref.Code, "%s", ref.Message)
	}
	return err
}

// listRequests is GET /alias-requests?status=waiting|closed.
func (a *Admin) listRequests(r *http.Request, _ string) (int, any, error) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "waiting"
	}
	if status != "waiting" && status != "closed" {
		return 0, nil, refuseAdmin(http.StatusBadRequest, "invalid_status", "status is waiting or closed.")
	}
	rs, err := a.st.AliasRequestsToReview(r.Context(), status == "waiting")
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, requestsOut(rs), nil
}

// WaitingCount is how many requests wait, for the admin menu.
type WaitingCount struct {
	Waiting int64 `json:"waiting"`
}

func (a *Admin) countRequests(r *http.Request, _ string) (int, any, error) {
	n, err := a.st.WaitingAliasRequests(r.Context())
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, WaitingCount{Waiting: n}, nil
}

func requestPath(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, refuseAdmin(http.StatusNotFound, "request_not_found", "There's no such request.")
	}
	return id, nil
}

func (a *Admin) approveRequest(r *http.Request, who string) (int, any, error) {
	id, err := requestPath(r)
	if err != nil {
		return 0, nil, err
	}
	by, _ := AdminFrom(r.Context())
	if err := a.st.ApproveAliasRequest(r.Context(), by.Actor(), id); err != nil {
		return 0, nil, storeRefusal(err)
	}
	a.log.Info("admin approved an alias request", "admin", who, "request", id)
	return http.StatusNoContent, nil, nil
}

func (a *Admin) rejectRequest(r *http.Request, who string) (int, any, error) {
	id, err := requestPath(r)
	if err != nil {
		return 0, nil, err
	}
	var in struct {
		Feedback string `json:"feedback"`
	}
	if err := decode(r, &in); err != nil {
		return 0, nil, err
	}
	by, _ := AdminFrom(r.Context())
	if err := a.st.RejectAliasRequest(r.Context(), by.Actor(), id, in.Feedback); err != nil {
		return 0, nil, storeRefusal(err)
	}
	a.log.Info("admin rejected an alias request", "admin", who, "request", id)
	return http.StatusNoContent, nil, nil
}

// HistoryEntry is one change of a radio's alias (R135): what, who made or
// approved it ("name (email)"), who asked for it when it was a request,
// how, and when.
type HistoryEntry struct {
	ID          int64     `json:"id"`
	Action      string    `json:"action"`
	AliasBefore *string   `json:"alias_before"`
	AliasAfter  *string   `json:"alias_after"`
	Via         string    `json:"via"`
	By          string    `json:"by"`
	RequestedBy string    `json:"requested_by,omitempty"`
	At          time.Time `json:"at"`
}

// UnitHistory is a radio's history and its waiting requests.
type UnitHistory struct {
	History  []HistoryEntry    `json:"history"`
	Requests []account.Request `json:"requests"`
}

// unitHistory is GET /systems/{system}/units/{unit}/history: a radio's
// alias history, newest first, and its waiting requests.
func (a *Admin) unitHistory(r *http.Request, _ string) (int, any, error) {
	sys, from, to, err := a.unitPath(r)
	if err != nil {
		return 0, nil, err
	}
	if from != to {
		return 0, nil, refuseAdmin(http.StatusNotFound, "unit_not_found", "History is kept for one radio, not a range.")
	}
	hs, err := a.st.UnitAliasHistory(r.Context(), sys, from)
	if err != nil {
		return 0, nil, err
	}
	rs, err := a.st.UnitAliasRequests(r.Context(), sys, from)
	if err != nil {
		return 0, nil, err
	}
	out := UnitHistory{History: make([]HistoryEntry, 0, len(hs)), Requests: requestsOut(rs).Requests}
	for _, h := range hs {
		e := HistoryEntry{ID: h.ID, Action: h.Action, AliasBefore: h.AliasBefore, AliasAfter: h.AliasAfter, Via: h.Via, At: h.At,
			By: account.PersonName(&h.AdminName, &h.AdminEmail)}
		if h.Requested {
			e.RequestedBy = account.PersonName(h.RequesterName, h.RequesterEmail)
		}
		out.History = append(out.History, e)
	}
	return http.StatusOK, out, nil
}
