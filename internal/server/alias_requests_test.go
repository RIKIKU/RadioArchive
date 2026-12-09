package server_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/public"
	"github.com/RIKIKU/RadioArchive/internal/server"
	"github.com/RIKIKU/RadioArchive/internal/store"
)

// Alias requests (SPEC.md R131-R136; issue #205, ADR 0077) as the server
// serves them: a radio's page through the gate, and the admins' review.
// The requests' own rules are the store's tests'; a listener's routes are
// the account's (internal/account) and the browser tests'.

// TestIntegrationUnitPage (R131, R32): a radio heard on a public call is
// shown with its own alias, or none, or the range its calls name it by; a
// radio heard only on hidden 1003, never heard, or of another system
// answers the one 404, as does one whose path isn't a radio.
func TestIntegrationUnitPage(t *testing.T) {
	e := newEnv(t)
	_, key := e.recorder(t)
	t0 := fixtureTime
	e.uploadAt(t, key, 1, 1001, nil, t0, 5001)
	e.uploadAt(t, key, 2, 1001, nil, t0.Add(time.Minute), 5150)
	e.uploadAt(t, key, 3, 1002, nil, t0.Add(2*time.Minute), 5207)
	e.uploadAt(t, key, 4, 1003, nil, t0.Add(3*time.Minute), 9003)
	e.mustAdmin(t, "PUT", fmt.Sprintf("/systems/%d/units/9003", e.sys), map[string]any{"alias": "Covert radio"}, 201)

	get := func(sys, unit int64) (answer, public.Unit) {
		t.Helper()
		a := e.pub(t, "GET", public.UnitURL(sys, unit), "")
		var u public.Unit
		if a.status == 200 {
			u = decodeJSON[public.Unit](t, a.body)
		}
		return a, u
	}
	if a, u := get(e.sys, 5001); a.status != 200 || u.Alias == nil || *u.Alias != "Engine 1" || u.In != nil || u.System.Label != "EX" ||
		a.header.Get("Cache-Control") != "no-store" {
		t.Errorf("5001: %s", a)
	}
	if a, u := get(e.sys, 5150); a.status != 200 || u.Alias != nil || u.In == nil || *u.In != "Portables" {
		t.Errorf("5150: %s", a)
	}
	if a, u := get(e.sys, 5207); a.status != 200 || u.Alias != nil || u.In != nil || u.ID != 5207 {
		t.Errorf("5207: %s", a)
	}
	never, _ := get(e.sys, 5999)
	if never.status != 404 || !strings.Contains(string(never.body), "unit_unavailable") {
		t.Fatalf("a radio never heard: %s", never)
	}
	for why, a := range map[string]answer{
		"9003, heard only on hidden 1003": e.pub(t, "GET", public.UnitURL(e.sys, 9003), ""),
		"another system's 5001":           e.pub(t, "GET", public.UnitURL(e.sys+1, 5001), ""),
		"not a radio":                     e.pub(t, "GET", "/api/v1/units/1.5100-5199", ""),
		"radio 0":                         e.pub(t, "GET", "/api/v1/units/1.0", ""),
		"no radio ID":                     e.pub(t, "GET", "/api/v1/units/1.", ""),
	} {
		if a.String() != never.String() {
			t.Errorf("%s answers\n%s\nbut a radio never heard answers\n%s", why, a, never)
		}
	}
}

// TestIntegrationAliasRequestReview (A63, A64, A68 at the admin API): the
// waiting count, the review list with who asked, approving (the unit is
// set, its history names the requester and the approver, the audit log has
// the change), rejecting without feedback refused and with it done, and a
// radio's history for admins alone.
func TestIntegrationAliasRequestReview(t *testing.T) {
	e := newEnv(t)
	_, key := e.recorder(t)
	e.uploadAt(t, key, 1, 1001, nil, fixtureTime, 5207)
	ctx := context.Background()
	if _, _, err := e.st.SignInAccount(ctx, store.SignIn{Issuer: "https://auth.example.test/", Subject: "b", Name: "Made Up B",
		Email: "b@example.test", At: fixtureTime}); err != nil {
		t.Fatal(err)
	}
	b := store.Person{Issuer: "https://auth.example.test/", Subject: "b"}
	add, err := e.st.SubmitAliasRequest(ctx, b, store.RequestInput{Kind: store.RequestAdd, SystemID: e.sys, Unit: 5207, Alias: "Tanker 7", Note: "Seen it"})
	if err != nil {
		t.Fatal(err)
	}
	change, err := e.st.SubmitAliasRequest(ctx, b, store.RequestInput{Kind: store.RequestChange, SystemID: e.sys, Unit: 5001, Alias: "Engine One"})
	if err != nil {
		t.Fatal(err)
	}
	if c := decodeJSON[server.WaitingCount](t, e.mustAdmin(t, "GET", "/alias-requests/count", nil, 200)); c.Waiting != 2 {
		t.Errorf("waiting = %d, want 2", c.Waiting)
	}
	list := decodeJSON[server.AdminRequests](t, e.mustAdmin(t, "GET", "/alias-requests", nil, 200)).Requests
	if len(list) != 2 || list[0].ID != add || list[0].RequestedBy != "Made Up B (b@example.test)" || *list[0].Note != "Seen it" ||
		list[1].Current == nil || *list[1].Current != "Engine 1" || list[0].System.Label != "EX" {
		t.Fatalf("the review list: %+v", list)
	}
	e.mustAdmin(t, "POST", fmt.Sprintf("/alias-requests/%d/approve", add), nil, 204)
	if u := decodeJSON[server.Unit](t, e.mustAdmin(t, "GET", fmt.Sprintf("/systems/%d/units/5207", e.sys), nil, 200)); u.Alias != "Tanker 7" {
		t.Errorf("5207 after approval: %+v", u)
	}
	e.wantRefusal(t, "POST", fmt.Sprintf("/alias-requests/%d/approve", add), nil, 409, "request_closed")
	e.wantRefusal(t, "POST", fmt.Sprintf("/alias-requests/%d/reject", change), map[string]any{"feedback": ""}, 422, "feedback_required")
	e.wantRefusal(t, "POST", "/alias-requests/999999/approve", nil, 404, "request_not_found")
	e.mustAdmin(t, "POST", fmt.Sprintf("/alias-requests/%d/reject", change), map[string]any{"feedback": "It's Engine 1"}, 204)
	closed := decodeJSON[server.AdminRequests](t, e.mustAdmin(t, "GET", "/alias-requests?status=closed", nil, 200)).Requests
	if len(closed) != 2 || closed[0].Status != "rejected" || closed[0].ReviewedBy != "Test Admin (test.admin@example.test)" || *closed[0].Feedback != "It's Engine 1" {
		t.Errorf("closed: %+v", closed)
	}
	h := decodeJSON[server.UnitHistory](t, e.mustAdmin(t, "GET", fmt.Sprintf("/systems/%d/units/5207/history", e.sys), nil, 200))
	if len(h.History) != 1 || h.History[0].Action != "created" || *h.History[0].AliasAfter != "Tanker 7" ||
		h.History[0].RequestedBy != "Made Up B (b@example.test)" || h.History[0].By != "Test Admin (test.admin@example.test)" {
		t.Errorf("5207's history: %+v", h)
	}
	// An admin's own change is history too, by them alone.
	e.mustAdmin(t, "PUT", fmt.Sprintf("/systems/%d/units/5207", e.sys), map[string]any{"alias": "Tanker Seven"}, 200)
	h = decodeJSON[server.UnitHistory](t, e.mustAdmin(t, "GET", fmt.Sprintf("/systems/%d/units/5207/history", e.sys), nil, 200))
	if len(h.History) != 2 || *h.History[0].AliasBefore != "Tanker 7" || h.History[0].RequestedBy != "" {
		t.Errorf("after the admin's change: %+v", h.History)
	}
	page := e.audit(t, "kind=unit")
	found := false
	for _, x := range page.Entries {
		if x.Thing == fmt.Sprintf("%d/5207", e.sys) && x.Action == "created" {
			found = true
		}
	}
	if !found {
		t.Errorf("the approval isn't in the audit log: %+v", page.Entries)
	}
	// Admins alone: nobody signed in is refused everything.
	for _, p := range []string{"/alias-requests", "/alias-requests/count", fmt.Sprintf("/systems/%d/units/5207/history", e.sys)} {
		if code, _ := e.adminReq(t, "", "GET", p, nil); code != 401 {
			t.Errorf("GET %s signed out = %d, want 401", p, code)
		}
	}
	if code, _ := e.adminReq(t, "", "POST", fmt.Sprintf("/alias-requests/%d/approve", change), nil); code != 401 {
		t.Errorf("approve signed out = %d", code)
	}
}

// TestIntegrationUnitPageOneSystem: where the catalogue holds one system,
// a radio is named by its ID alone too; with two, the ID alone is no
// radio's.
func TestIntegrationUnitPageOneSystem(t *testing.T) {
	e := newEnv(t)
	_, key := e.recorder(t)
	e.uploadAt(t, key, 1, 1001, nil, fixtureTime, 5001)
	if a := e.pub(t, "GET", "/api/v1/units/5001", ""); a.status != 200 || decodeJSON[public.Unit](t, a.body).System.ID != e.sys {
		t.Errorf("5001 alone, one system: %s", a)
	}
	e.fixture(t)
	if a := e.pub(t, "GET", "/api/v1/units/5001", ""); a.status != 404 {
		t.Errorf("5001 alone, two systems: %s", a)
	}
	if a := e.pub(t, "GET", public.UnitURL(e.sys, 5001), ""); a.status != 200 {
		t.Errorf("1.5001, two systems: %s", a)
	}
}
