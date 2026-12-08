package account

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/gate"
	"github.com/RIKIKU/RadioArchive/internal/store"
)

// fakeRequests is a made-up store of alias requests: what it was asked,
// and one request for every listing. The rules themselves are the store's
// tests' (internal/store, real PostgreSQL).
type fakeRequests struct {
	mu        sync.Mutex
	submitted []store.RequestInput
	by        []store.Person
	refuse    error
}

func (f *fakeRequests) SubmitAliasRequest(_ context.Context, by store.Person, in store.RequestInput) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != nil {
		return 0, f.refuse
	}
	f.submitted = append(f.submitted, in)
	f.by = append(f.by, by)
	return int64(len(f.submitted)), nil
}

func (f *fakeRequests) EditAliasRequest(context.Context, store.Person, int64, string, string) error {
	return nil
}

func (f *fakeRequests) WithdrawAliasRequest(context.Context, store.Person, int64) error { return nil }

func (f *fakeRequests) MyAliasRequests(_ context.Context, by store.Person) ([]store.AliasRequest, error) {
	name, mail, alias := "Made Up", email, "Engine 7"
	return []store.AliasRequest{{ID: 1, Kind: store.RequestAdd, SystemID: 1, SystemLabel: "EX", SystemName: "Example network",
		Unit: 5007, Alias: &alias, Status: store.RequestWaiting, Requester: by, RequesterName: &name, RequesterEmail: &mail,
		ReviewerName: &name, ReviewerEmail: &mail, CreatedAt: time.Now(), UpdatedAt: time.Now()}}, nil
}

// heardUnits: radios 5000-5999 of system 1 are heard on public calls; any
// other answers as never heard (R32).
type heardUnits struct{}

func (heardUnits) UnitHeard(_ context.Context, sys, unit int64) (gate.HeardUnit, bool, error) {
	if sys == 1 && unit >= 5000 && unit <= 5999 {
		return gate.HeardUnit{System: sys, ID: unit}, true, nil
	}
	return gate.HeardUnit{}, false, nil
}

// TestAliasRequests (R131-R134; ADR 0077): a signed-in listener's requests
// go to the store as theirs, only for a radio listeners may be shown (a
// radio heard only on hidden talkgroups is refused as one never heard,
// before the store is asked); signed out, or from another site, nothing
// is asked; the store's refusals come back with its status; and a
// listener's listing never names who reviewed or asked.
func TestAliasRequests(t *testing.T) {
	w := newWorld(t)
	body := `{"kind":"add","system":1,"unit":5007,"alias":"Engine 7","note":"Heard it on the fireground"}`
	if resp := w.do(t, "POST", RequestsPath, body, "Origin", w.app.URL); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("signed out: POST = %d, want 401", resp.StatusCode)
	}
	if resp := w.do(t, "GET", RequestsPath, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("signed out: GET = %d, want 401", resp.StatusCode)
	}
	w.signIn(t, "/")
	if resp := w.do(t, "POST", RequestsPath, body, "Origin", "https://elsewhere.example.test"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("from another site: POST = %d, want 403", resp.StatusCode)
	}
	if resp := w.do(t, "POST", RequestsPath, body, "Origin", w.app.URL); resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST = %d, want 201", resp.StatusCode)
	}
	// A radio never heard publicly, or another system's: the unit's own 404.
	for _, b := range []string{
		`{"kind":"add","system":1,"unit":9003,"alias":"Covert radio"}`,
		`{"kind":"add","system":2,"unit":5007,"alias":"Engine 7"}`,
	} {
		resp := w.do(t, "POST", RequestsPath, b, "Origin", w.app.URL)
		got, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(got), `"unit_unavailable"`) {
			t.Errorf("POST %s = %d %s, want 404 unit_unavailable", b, resp.StatusCode, got)
		}
	}
	if resp := w.do(t, "POST", RequestsPath, `{"kind":"add","system":1,"unit":5007,"colour":"red"}`, "Origin", w.app.URL); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("an unknown field: POST = %d, want 400", resp.StatusCode)
	}
	if len(w.reqs.submitted) != 1 || w.reqs.submitted[0].Unit != 5007 || w.reqs.submitted[0].Alias != "Engine 7" ||
		w.reqs.by[0] != (store.Person{Issuer: w.p.Issuer(), Subject: subject}) {
		t.Errorf("the store was asked %+v by %+v", w.reqs.submitted, w.reqs.by)
	}

	w.reqs.refuse = &store.Refusal{Kind: store.RefusedConflict, Code: "request_waiting", Message: "You already have a request waiting for 5007."}
	resp := w.do(t, "POST", RequestsPath, body, "Origin", w.app.URL)
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(got), `"request_waiting"`) {
		t.Errorf("refused by the store: %d %s, want 409 request_waiting", resp.StatusCode, got)
	}

	resp = w.do(t, "GET", RequestsPath, "")
	got, _ = io.ReadAll(resp.Body)
	var list struct {
		Requests []map[string]any `json:"requests"`
	}
	if err := json.Unmarshal(got, &list); err != nil || resp.StatusCode != 200 || len(list.Requests) != 1 {
		t.Fatalf("GET = %d %s", resp.StatusCode, got)
	}
	for _, k := range []string{"requested_by", "reviewed_by"} {
		if _, ok := list.Requests[0][k]; ok {
			t.Errorf("a listener's listing names %s: %s", k, got)
		}
	}
	if strings.Contains(string(got), email) {
		t.Errorf("a listener's listing holds an email address: %s", got)
	}
	// Edits and withdrawals need the same site too.
	if resp := w.do(t, "PUT", RequestsPath+"/1", `{"alias":"Engine 8"}`, "Origin", "https://elsewhere.example.test"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("edit from another site = %d, want 403", resp.StatusCode)
	}
	if resp := w.do(t, "POST", RequestsPath+"/1/withdraw", "", "Origin", w.app.URL); resp.StatusCode != http.StatusNoContent {
		t.Errorf("withdraw = %d, want 204", resp.StatusCode)
	}
	if resp := w.do(t, "POST", RequestsPath+"/x/withdraw", "", "Origin", w.app.URL); resp.StatusCode != http.StatusNotFound {
		t.Errorf("withdraw a request that isn't one = %d, want 404", resp.StatusCode)
	}
	// Nothing of the request reached the log (A32): newWorld's check does
	// the listener; here, the alias and the note.
	for _, s := range []string{"Engine 7", "fireground"} {
		if strings.Contains(w.logs.String(), s) {
			t.Errorf("the log holds %q", s)
		}
	}
}
