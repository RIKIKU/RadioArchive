package store_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/store"
	"github.com/RIKIKU/RadioArchive/internal/store/storetest"
)

// Listeners' sessions (ADR 0022): kept under a hash, live until they
// expire, renewed, ended one at a time with their ID token, ended for a
// whole account, and swept once expired.
func TestIntegrationListenerSessions(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, storetest.FreshURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const iss = "https://auth.example.test/application/o/radioarchive/"
	now := time.Now().UTC().Truncate(time.Microsecond)
	hash := func(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }
	// Every session's account has a row (ADR 0025), as a sign-in makes it.
	for _, sub := range []string{"42", "43"} {
		if _, _, err := st.SignInAccount(ctx, store.SignIn{Issuer: iss, Subject: sub, At: now}); err != nil {
			t.Fatal(err)
		}
	}
	start := func(h []byte, sub, tok string, expires time.Time) {
		t.Helper()
		if err := st.StartListenerSession(ctx, h, store.ListenerSession{Issuer: iss, Subject: sub, Name: "Made Up",
			Email: "listener@example.test", LastUsed: now, Expires: expires}, tok); err != nil {
			t.Fatal(err)
		}
	}
	start(hash(1), "42", "made-up-id-token", now.Add(time.Hour))
	start(hash(2), "42", "", now.Add(time.Hour))
	start(hash(3), "43", "", now.Add(time.Minute))

	se, err := st.ListenerSession(ctx, hash(1), now)
	if err != nil || se == nil || se.Issuer != iss || se.Subject != "42" || se.Name != "Made Up" ||
		se.Email != "listener@example.test" || !se.LastUsed.Equal(now) || !se.Expires.Equal(now.Add(time.Hour)) ||
		se.Role != store.RoleListener || se.Status != store.StatusActive {
		t.Fatalf("ListenerSession = %+v, %v", se, err)
	}
	// A session whose account has no row isn't one.
	if err := st.StartListenerSession(ctx, hash(8), store.ListenerSession{Issuer: iss, Subject: "44",
		LastUsed: now, Expires: now.Add(time.Hour)}, ""); err != nil {
		t.Fatal(err)
	}
	if se, err := st.ListenerSession(ctx, hash(8), now); se != nil || err != nil {
		t.Errorf("a session with no account: %+v, %v", se, err)
	}
	if _, err := st.EndListenerSession(ctx, hash(8)); err != nil {
		t.Fatal(err)
	}
	if se, err := st.ListenerSession(ctx, hash(9), now); se != nil || err != nil {
		t.Errorf("no such session: %+v, %v", se, err)
	}
	if se, err := st.ListenerSession(ctx, hash(3), now.Add(time.Minute)); se != nil || err != nil {
		t.Errorf("an expired session is live: %+v, %v", se, err)
	}
	if err := st.StartListenerSession(ctx, []byte("short"), store.ListenerSession{Issuer: iss, Subject: "42",
		LastUsed: now, Expires: now}, ""); err == nil {
		t.Error("a session kept under something that isn't a SHA-256")
	}

	later := now.Add(2 * time.Hour)
	if err := st.RenewListenerSession(ctx, hash(1), later, later.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if se, _ := st.ListenerSession(ctx, hash(1), later); se == nil || !se.LastUsed.Equal(later) {
		t.Errorf("renewed: %+v", se)
	}

	if tok, err := st.EndListenerSession(ctx, hash(1)); err != nil || tok != "made-up-id-token" {
		t.Errorf("EndListenerSession = %q, %v", tok, err)
	}
	if tok, err := st.EndListenerSession(ctx, hash(1)); err != nil || tok != "" {
		t.Errorf("ended twice = %q, %v", tok, err)
	}
	start(hash(4), "42", "", now.Add(time.Hour))
	if n, err := st.EndAccountListenerSessions(ctx, store.Actor{Subject: "admin", Via: store.ViaBrowser}, iss, "42"); err != nil || n != 2 {
		t.Errorf("EndAccountListenerSessions = %d, %v; want 2", n, err)
	}
	if n, err := st.EndExpiredListenerSessions(ctx, now.Add(time.Minute)); err != nil || n != 1 {
		t.Errorf("EndExpiredListenerSessions = %d, %v; want 1", n, err)
	}
	var left int
	if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM listener_sessions`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d sessions left, %v", left, err)
	}
}

// Back-channel logout (ADR 0066): a sid ends only the account's sessions
// from that Authentik session; no sid ends all of the account's.
func TestIntegrationEndAuthentikSession(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, storetest.FreshURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const iss = "https://auth.example.test/application/o/radioarchive/"
	now := time.Now().UTC().Truncate(time.Microsecond)
	hash := func(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }
	for _, sub := range []string{"42", "43"} {
		if _, _, err := st.SignInAccount(ctx, store.SignIn{Issuer: iss, Subject: sub, At: now}); err != nil {
			t.Fatal(err)
		}
	}
	start := func(h []byte, sub, sid string) {
		t.Helper()
		if err := st.StartListenerSession(ctx, h, store.ListenerSession{Issuer: iss, Subject: sub, AuthentikSID: sid,
			LastUsed: now, Expires: now.Add(time.Hour)}, ""); err != nil {
			t.Fatal(err)
		}
	}
	start(hash(1), "42", "sid-a")
	start(hash(2), "42", "sid-a")
	start(hash(3), "42", "sid-b")
	start(hash(4), "42", "") // signed in before sids were kept
	start(hash(5), "43", "sid-a")
	live := func(b byte) bool {
		t.Helper()
		se, err := st.ListenerSession(ctx, hash(b), now)
		if err != nil {
			t.Fatal(err)
		}
		return se != nil
	}

	// Another account's sid, or one no session has, ends nothing.
	if n, err := st.EndAuthentikSession(ctx, iss, "42", "sid-c"); err != nil || n != 0 {
		t.Errorf("an unknown sid = %d, %v", n, err)
	}
	if n, err := st.EndAuthentikSession(ctx, "https://other.example.test/", "42", "sid-a"); err != nil || n != 0 {
		t.Errorf("another issuer = %d, %v", n, err)
	}
	if n, err := st.EndAuthentikSession(ctx, iss, "42", "sid-a"); err != nil || n != 2 {
		t.Errorf("sid-a = %d, %v; want 2", n, err)
	}
	for b, want := range map[byte]bool{1: false, 2: false, 3: true, 4: true, 5: true} {
		if live(b) != want {
			t.Errorf("after sid-a, session %d live %v, want %v", b, !want, want)
		}
	}
	if n, err := st.EndAuthentikSession(ctx, iss, "42", ""); err != nil || n != 2 {
		t.Errorf("the account = %d, %v; want 2", n, err)
	}
	if live(3) || live(4) || !live(5) {
		t.Error("ending the account's sessions: 3 and 4 should end, 43's 5 stay")
	}
	var sid *string
	if err := st.Pool.QueryRow(ctx, `SELECT authentik_sid FROM listener_sessions WHERE subject = '43'`).Scan(&sid); err != nil || sid == nil || *sid != "sid-a" {
		t.Errorf("the kept sid = %v, %v", sid, err)
	}
}
