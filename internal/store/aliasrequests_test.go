package store_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/store"
	"github.com/RIKIKU/RadioArchive/internal/store/db"
)

// Alias requests (SPEC.md R131-R136; issue #205, ADR 0077), against real
// PostgreSQL. Made-up radios of the test fixture's system EX.

const exID = 1

func requestsStore(t *testing.T) *store.Store {
	t.Helper()
	st := accountsStore(t)
	if _, err := st.Pool.Exec(context.Background(), `INSERT INTO systems (id, label, name) VALUES (1, 'EX', 'Example network')`); err != nil {
		t.Fatal(err)
	}
	return st
}

// listener signs a listener in (their account row) and is them.
func listener(t *testing.T, st *store.Store, sub string) store.Person {
	t.Helper()
	signIn(t, st, sub, sub+"@example.test", true, "")
	return store.Person{Issuer: accountsIssuer, Subject: sub}
}

// setUnit is an admin's own change of a radio's alias, audited, as the
// admin API makes it: "" deletes the unit.
func setUnit(t *testing.T, st *store.Store, unit int64, alias string, del bool) {
	t.Helper()
	ctx := context.Background()
	thing := fmt.Sprintf("%d/%d", exID, unit)
	err := st.Audited(ctx, by("admin"), func(q *db.Queries, au *store.Audit) error {
		if err := au.Lock(store.AuditUnit, thing); err != nil {
			return err
		}
		var before any
		if u, err := q.GetUnit(ctx, db.GetUnitParams{SystemID: exID, FirstID: unit, LastID: unit}); err == nil {
			before = store.UnitRecord{SystemID: exID, From: unit, To: unit, Alias: u.Alias}
		}
		if del {
			if _, err := q.DeleteUnit(ctx, db.DeleteUnitParams{SystemID: exID, FirstID: unit, LastID: unit}); err != nil {
				return err
			}
			return au.Record(store.Change{Kind: store.AuditUnit, Thing: thing, Label: "EX", Before: before})
		}
		if _, err := q.PutUnit(ctx, db.PutUnitParams{SystemID: exID, FirstID: unit, LastID: unit, Alias: alias}); err != nil {
			return err
		}
		return au.Record(store.Change{Kind: store.AuditUnit, Thing: thing, Label: "EX", Before: before,
			After: store.UnitRecord{SystemID: exID, From: unit, To: unit, Alias: alias}})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func alias(t *testing.T, st *store.Store, unit int64) (string, bool) {
	t.Helper()
	u, err := st.GetUnit(context.Background(), db.GetUnitParams{SystemID: exID, FirstID: unit, LastID: unit})
	if err != nil {
		return "", false
	}
	return u.Alias, true
}

func submit(t *testing.T, st *store.Store, p store.Person, kind string, unit int64, a, note string) int64 {
	t.Helper()
	id, err := st.SubmitAliasRequest(context.Background(), p, store.RequestInput{Kind: kind, SystemID: exID, Unit: unit, Alias: a, Note: note})
	if err != nil {
		t.Fatalf("submit %s %d %q: %v", kind, unit, a, err)
	}
	return id
}

// wantRefused wants err to be the store's refusal with this code.
func wantRefused(t *testing.T, what string, err error, code string) {
	t.Helper()
	var r *store.Refusal
	if !errors.As(err, &r) || r.Code != code || r.Message == "" {
		t.Errorf("%s: %v, want the refusal %q", what, err, code)
	}
}

func requestByID(t *testing.T, rs []store.AliasRequest, id int64) store.AliasRequest {
	t.Helper()
	for _, r := range rs {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no request %d in %+v", id, rs)
	return store.AliasRequest{}
}

func mineNow(t *testing.T, st *store.Store, p store.Person, id int64) store.AliasRequest {
	t.Helper()
	rs, err := st.MyAliasRequests(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return requestByID(t, rs, id)
}

func auditUnitEntries(t *testing.T, st *store.Store, thing string) int {
	t.Helper()
	var n int
	if err := st.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE kind = 'unit' AND thing = $1`, thing).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestIntegrationAliasRequestApproved (A63): B asks for an alias for 5007,
// which has none; the admins' count is 1; approving it adds the unit as
// asked, in the audit log and in 5007's history, naming B as the one who
// asked and the admin as the one who approved; B's request is approved.
func TestIntegrationAliasRequestApproved(t *testing.T) {
	ctx := context.Background()
	st := requestsStore(t)
	b := listener(t, st, "b")
	id := submit(t, st, b, store.RequestAdd, 5007, "  Engine 7 ", "Heard on the fireground")
	if n, _ := st.WaitingAliasRequests(ctx); n != 1 {
		t.Errorf("waiting = %d, want 1", n)
	}
	rs, err := st.AliasRequestsToReview(ctx, true)
	if err != nil || len(rs) != 1 || *rs[0].Alias != "Engine 7" || rs[0].Current != nil || rs[0].RequesterName == nil ||
		*rs[0].RequesterName != "Made Up b" || *rs[0].Note != "Heard on the fireground" || rs[0].SystemLabel != "EX" {
		t.Fatalf("to review: %+v, %v", rs, err)
	}
	if err := st.ApproveAliasRequest(ctx, by("admin"), id); err != nil {
		t.Fatal(err)
	}
	if a, ok := alias(t, st, 5007); !ok || a != "Engine 7" {
		t.Errorf("5007 is %q (%v), want Engine 7", a, ok)
	}
	r := mineNow(t, st, b, id)
	if r.Status != store.RequestApproved || r.ClosedAt == nil || *r.ReviewerName != "Made Up admin" {
		t.Errorf("B's request: %+v", r)
	}
	if n, _ := st.WaitingAliasRequests(ctx); n != 0 {
		t.Errorf("waiting after approval = %d", n)
	}
	h, err := st.UnitAliasHistory(ctx, exID, 5007)
	if err != nil || len(h) != 1 || h[0].Action != store.Created || *h[0].AliasAfter != "Engine 7" || !h[0].Requested ||
		*h[0].RequesterName != "Made Up b" || h[0].AdminName != "Made Up admin" || *h[0].RequestID != id {
		t.Errorf("history: %+v, %v", h, err)
	}
	if n := auditUnitEntries(t, st, "1/5007"); n != 1 {
		t.Errorf("audit entries for 1/5007: %d, want 1", n)
	}
	// Approving it again: it isn't waiting.
	wantRefused(t, "approved twice", st.ApproveAliasRequest(ctx, by("admin"), id), "request_closed")
}

// TestIntegrationAliasRequestRejected (A64): a change rejected with
// feedback leaves the alias; rejecting without feedback is refused.
func TestIntegrationAliasRequestRejected(t *testing.T) {
	ctx := context.Background()
	st := requestsStore(t)
	setUnit(t, st, 5001, "Engine 1", false)
	b := listener(t, st, "b")
	id := submit(t, st, b, store.RequestChange, 5001, "Engine 7", "")
	wantRefused(t, "no feedback", st.RejectAliasRequest(ctx, by("admin"), id, "  "), "feedback_required")
	if err := st.RejectAliasRequest(ctx, by("admin"), id, "Wrong engine"); err != nil {
		t.Fatal(err)
	}
	if a, _ := alias(t, st, 5001); a != "Engine 1" {
		t.Errorf("5001 is %q after the rejection", a)
	}
	r := mineNow(t, st, b, id)
	if r.Status != store.RequestRejected || r.Feedback == nil || *r.Feedback != "Wrong engine" || *r.AliasWas != "Engine 1" {
		t.Errorf("B's request: %+v", r)
	}
	if h, _ := st.UnitAliasHistory(ctx, exID, 5001); len(h) != 1 {
		t.Errorf("a rejection wrote history: %+v", h)
	}
	wantRefused(t, "edit a rejected request", st.EditAliasRequest(ctx, b, id, "Engine 8", ""), "request_closed")
}

// TestIntegrationAliasRequestOutOfDate (A65): a change whose radio an
// admin renames first is "changed since requested", with the current and
// proposed aliases, and approving it sets exactly what was asked; an add
// whose radio gains an alias first can't be approved, and stays waiting.
// Editing a request records the radio as seen again.
func TestIntegrationAliasRequestOutOfDate(t *testing.T) {
	ctx := context.Background()
	st := requestsStore(t)
	setUnit(t, st, 5001, "Engine 1", false)
	b := listener(t, st, "b")
	change := submit(t, st, b, store.RequestChange, 5001, "Engine One", "")
	if r := mineNow(t, st, b, change); r.ChangedSince {
		t.Errorf("changed since requested before any change: %+v", r)
	}
	setUnit(t, st, 5001, "Engine 1 North", false)
	r := mineNow(t, st, b, change)
	if !r.ChangedSince || *r.Current != "Engine 1 North" || *r.Alias != "Engine One" {
		t.Errorf("after the rename: %+v", r)
	}
	if err := st.EditAliasRequest(ctx, b, change, "Engine One North", "Edited"); err != nil {
		t.Fatal(err)
	}
	if r := mineNow(t, st, b, change); r.ChangedSince || *r.Alias != "Engine One North" || *r.AliasWas != "Engine 1 North" || *r.Note != "Edited" {
		t.Errorf("after editing: %+v", r)
	}
	setUnit(t, st, 5001, "Engine 1 South", false)
	if err := st.ApproveAliasRequest(ctx, by("admin"), change); err != nil {
		t.Fatal(err)
	}
	if a, _ := alias(t, st, 5001); a != "Engine One North" {
		t.Errorf("approved as asked: %q", a)
	}

	add := submit(t, st, b, store.RequestAdd, 5008, "Tanker 8", "")
	setUnit(t, st, 5008, "Tanker Eight", false)
	if r := mineNow(t, st, b, add); r.NowAliasedAs != "Tanker Eight" {
		t.Errorf("the add after 5008 gained an alias: %+v", r)
	}
	wantRefused(t, "approve the add", st.ApproveAliasRequest(ctx, by("admin"), add), "unit_has_alias")
	if r := mineNow(t, st, b, add); r.Status != store.RequestWaiting {
		t.Errorf("the refused add: %+v", r)
	}
	if a, _ := alias(t, st, 5008); a != "Tanker Eight" {
		t.Errorf("5008 after the refused approval: %q", a)
	}
	// A unit of its own with no alias is a radio with none: an add is
	// asked and approved for it.
	setUnit(t, st, 5009, "", false)
	add9 := submit(t, st, b, store.RequestAdd, 5009, "Pumper 9", "")
	if err := st.ApproveAliasRequest(ctx, by("admin"), add9); err != nil {
		t.Fatal(err)
	}
	if a, _ := alias(t, st, 5009); a != "Pumper 9" {
		t.Errorf("5009: %q", a)
	}
}

// TestIntegrationAliasRequestRules (A66): what a request is checked
// against when it's made (R132, R133).
func TestIntegrationAliasRequestRules(t *testing.T) {
	ctx := context.Background()
	st := requestsStore(t)
	setUnit(t, st, 5001, "Engine 1", false)
	b := listener(t, st, "b")
	c := listener(t, st, "c")
	try := func(p store.Person, kind string, unit int64, a, note string) error {
		_, err := st.SubmitAliasRequest(ctx, p, store.RequestInput{Kind: kind, SystemID: exID, Unit: unit, Alias: a, Note: note})
		return err
	}
	for _, x := range []struct {
		what, kind string
		unit       int64
		alias      string
		code       string
	}{
		{"an add for a radio with an alias", store.RequestAdd, 5001, "Engine One", "unit_has_alias"},
		{"a change for a radio with none", store.RequestChange, 5002, "Engine 2", "unit_has_no_alias"},
		{"a delete for a radio with none", store.RequestDelete, 5002, "", "unit_has_no_alias"},
		{"a change to the same alias", store.RequestChange, 5001, " Engine 1 ", "alias_unchanged"},
		{"no alias", store.RequestAdd, 5002, "   ", "invalid_alias"},
		{"101 bytes", store.RequestAdd, 5002, strings.Repeat("x", 101), "invalid_alias"},
		{"a control character", store.RequestAdd, 5002, "Engine\x072", "invalid_alias"},
		{"a semicolon", store.RequestAdd, 5002, "Engine;2", "invalid_alias"},
		{"=", store.RequestAdd, 5002, "=SUM(A1)", "invalid_alias"},
		{"+", store.RequestAdd, 5002, "+61", "invalid_alias"},
		{"-", store.RequestAdd, 5002, "-2", "invalid_alias"},
		{"@", store.RequestAdd, 5002, "@here", "invalid_alias"},
		{"a kind there isn't", "rename", 5002, "Engine 2", "invalid_kind"},
	} {
		wantRefused(t, x.what, try(b, x.kind, x.unit, x.alias, ""), x.code)
	}
	wantRefused(t, "a note of 501 characters", try(b, store.RequestAdd, 5002, "Engine 2", strings.Repeat("é", 501)), "invalid_note")
	_, err := st.SubmitAliasRequest(ctx, b, store.RequestInput{Kind: store.RequestAdd, SystemID: 99, Unit: 5002, Alias: "Engine 2"})
	wantRefused(t, "a system there isn't", err, "unit_not_found")
	if err := try(b, store.RequestAdd, 5002, strings.Repeat("x", 100), strings.Repeat("é", 500)); err != nil {
		t.Errorf("100 bytes and a 500-character note: %v", err)
	}

	// One waiting per person per radio: B edits the one they have. C may
	// ask for the same radio.
	wantRefused(t, "a second for 5002", try(b, store.RequestAdd, 5002, "Engine Two", ""), "request_waiting")
	if err := try(c, store.RequestAdd, 5002, "Engine Two", ""); err != nil {
		t.Errorf("another person's request for 5002: %v", err)
	}
	// 20 waiting in all.
	for u := int64(6000); u < 6019; u++ {
		submit(t, st, b, store.RequestAdd, u, fmt.Sprintf("Radio %d", u), "")
	}
	wantRefused(t, "a 21st", try(b, store.RequestAdd, 6100, "Radio", ""), "too_many_requests")
	rs, _ := st.MyAliasRequests(ctx, b)
	if err := st.WithdrawAliasRequest(ctx, b, rs[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := try(b, store.RequestAdd, 6100, "Radio", ""); err != nil {
		t.Errorf("after withdrawing one: %v", err)
	}
	// Someone else's request: not theirs to edit or withdraw.
	wantRefused(t, "C withdraws B's", st.WithdrawAliasRequest(ctx, c, rs[1].ID), "request_not_found")
	wantRefused(t, "C edits B's", st.EditAliasRequest(ctx, c, rs[1].ID, "Mine now", ""), "request_not_found")
	if r := mineNow(t, st, b, rs[0].ID); r.Status != store.RequestWithdrawn {
		t.Errorf("withdrawn: %+v", r)
	}
}

// TestIntegrationAliasRequestDelete: an approved deletion deletes the unit
// and closes the radio's other waiting changes and deletions as "unit
// deleted"; an admin deleting it does the same; a closed request still
// shows the alias it was about.
func TestIntegrationAliasRequestDelete(t *testing.T) {
	ctx := context.Background()
	st := requestsStore(t)
	setUnit(t, st, 5001, "Engine 1", false)
	setUnit(t, st, 5002, "Engine 2", false)
	b := listener(t, st, "b")
	c := listener(t, st, "c")
	del := submit(t, st, b, store.RequestDelete, 5001, "", "Gone")
	other := submit(t, st, c, store.RequestChange, 5001, "Engine One", "")
	if err := st.ApproveAliasRequest(ctx, by("admin"), del); err != nil {
		t.Fatal(err)
	}
	if _, ok := alias(t, st, 5001); ok {
		t.Error("5001's unit is still there")
	}
	if r := mineNow(t, st, b, del); r.Status != store.RequestApproved {
		t.Errorf("the deletion: %+v", r)
	}
	if r := mineNow(t, st, c, other); r.Status != store.RequestUnitDeleted || *r.AliasWas != "Engine 1" || r.Current != nil {
		t.Errorf("the other request: %+v", r)
	}
	h, _ := st.UnitAliasHistory(ctx, exID, 5001)
	if len(h) != 2 || h[0].Action != store.Deleted || *h[0].AliasBefore != "Engine 1" || h[0].AliasAfter != nil || !h[0].Requested {
		t.Errorf("history: %+v", h)
	}
	mine := submit(t, st, c, store.RequestChange, 5002, "Engine Two", "")
	setUnit(t, st, 5002, "", true)
	if r := mineNow(t, st, c, mine); r.Status != store.RequestUnitDeleted {
		t.Errorf("after an admin deleted 5002: %+v", r)
	}
	// A range's change writes no radio history.
	err := st.Audited(ctx, by("admin"), func(q *db.Queries, au *store.Audit) error {
		if _, err := q.PutUnit(ctx, db.PutUnitParams{SystemID: exID, FirstID: 5100, LastID: 5199, Alias: "Portables"}); err != nil {
			return err
		}
		return au.Record(store.Change{Kind: store.AuditUnit, Thing: "1/5100-5199", Label: "EX", After: store.UnitRecord{SystemID: exID, From: 5100, To: 5199, Alias: "Portables"}})
	})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM alias_changes WHERE unit BETWEEN 5100 AND 5199`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a range's history entries: %d, %v", n, err)
	}
}

// TestIntegrationAliasRequestPeople (A67, R134): disabling someone
// withdraws their waiting requests; deleting them withdraws theirs and
// clears every note, and their approved request is still in the history,
// by "deleted user" (no name).
func TestIntegrationAliasRequestPeople(t *testing.T) {
	ctx := context.Background()
	st := requestsStore(t)
	signIn(t, st, "admin", "admin@example.test", true, "admin@example.test")
	b := listener(t, st, "b")
	c := listener(t, st, "c")
	waitingB := submit(t, st, b, store.RequestAdd, 5007, "Engine 7", "Note B")
	if _, err := st.SetAccountStatus(ctx, accountsIssuer, by("admin"), "b", store.StatusDisabled); err != nil {
		t.Fatal(err)
	}
	if r := mineNow(t, st, b, waitingB); r.Status != store.RequestWithdrawn {
		t.Errorf("after disabling B: %+v", r)
	}
	approved := submit(t, st, c, store.RequestAdd, 5008, "Engine 8", "Note C")
	waitingC := submit(t, st, c, store.RequestAdd, 5009, "Engine 9", "Note C again")
	if err := st.ApproveAliasRequest(ctx, by("admin"), approved); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteAccount(ctx, accountsIssuer, by("admin"), "c", nil); err != nil {
		t.Fatal(err)
	}
	rs, _ := st.AliasRequestsToReview(ctx, false)
	got := requestByID(t, rs, waitingC)
	if got.Status != store.RequestWithdrawn || got.Note != nil || got.RequesterName != nil {
		t.Errorf("C's waiting request after deleting C: %+v", got)
	}
	if got := requestByID(t, rs, approved); got.Note != nil {
		t.Errorf("C's approved request kept its note: %+v", got)
	}
	h, _ := st.UnitAliasHistory(ctx, exID, 5008)
	if len(h) != 1 || !h[0].Requested || h[0].RequesterName != nil {
		t.Errorf("5008's history after deleting C: %+v", h)
	}
}

// TestIntegrationAliasRequestReviewedOnce: two admins approving at once,
// one approves and the other is told it's closed; an approval and its
// owner's withdrawal at once, one of them.
func TestIntegrationAliasRequestReviewedOnce(t *testing.T) {
	ctx := context.Background()
	st := requestsStore(t)
	b := listener(t, st, "b")
	for round := 0; round < 5; round++ {
		id := submit(t, st, b, store.RequestAdd, int64(7000+round), "Radio", "")
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if i == 1 && round%2 == 1 {
					errs[i] = st.WithdrawAliasRequest(ctx, b, id)
					return
				}
				errs[i] = st.ApproveAliasRequest(ctx, by(fmt.Sprint("admin", i)), id)
			}()
		}
		wg.Wait()
		ok := 0
		for _, err := range errs {
			if err == nil {
				ok++
			} else {
				wantRefused(t, "the second", err, "request_closed")
			}
		}
		if ok != 1 {
			t.Errorf("round %d: %v, want exactly one to succeed", round, errs)
		}
	}
}

// TestIntegrationAliasRequestQuotaAtOnce (R133; security review,
// 2026-12-14): one person's submissions for different radios at once can't
// pass 20 waiting between them. With 17 waiting, of 12 at once exactly 3
// are made and the others refused as too many; another person's aren't
// held back by them.
func TestIntegrationAliasRequestQuotaAtOnce(t *testing.T) {
	ctx := context.Background()
	st := requestsStore(t)
	b := listener(t, st, "b")
	c := listener(t, st, "c")
	for u := int64(6000); u < 6017; u++ {
		submit(t, st, b, store.RequestAdd, u, fmt.Sprintf("Radio %d", u), "")
	}
	for round := 0; round < 3; round++ {
		base := int64(7000 + 100*round)
		var wg sync.WaitGroup
		errs := make([]error, 12)
		start := make(chan struct{})
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[i] = st.SubmitAliasRequest(ctx, b, store.RequestInput{Kind: store.RequestAdd, SystemID: exID,
					Unit: base + int64(i), Alias: "Radio"})
			}()
		}
		var cErr error
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, cErr = st.SubmitAliasRequest(ctx, c, store.RequestInput{Kind: store.RequestAdd, SystemID: exID, Unit: base + 50, Alias: "Radio"})
		}()
		close(start)
		wg.Wait()
		made := 0
		for _, err := range errs {
			if err == nil {
				made++
			} else {
				wantRefused(t, "one past 20", err, "too_many_requests")
			}
		}
		if made != 3 {
			t.Errorf("round %d: %d made, want 3 (%v)", round, made, errs)
		}
		if cErr != nil {
			t.Errorf("round %d: C's request: %v", round, cErr)
		}
		var n int
		if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM alias_requests WHERE status = 'waiting' AND requester_subject = 'b'`).Scan(&n); err != nil || n != store.MaxWaitingRequests {
			t.Fatalf("round %d: %d waiting, %v; want %d", round, n, err, store.MaxWaitingRequests)
		}
		// Withdraw three, so the next round races for them again.
		rs, err := st.MyAliasRequests(ctx, b)
		if err != nil {
			t.Fatal(err)
		}
		left := 3
		for _, r := range rs {
			if r.Status == store.RequestWaiting && left > 0 {
				if err := st.WithdrawAliasRequest(ctx, b, r.ID); err != nil {
					t.Fatal(err)
				}
				left--
			}
		}
	}
}
