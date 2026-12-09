package account

import (
	"io"
	"net/url"
	"strings"
	"testing"
)

// R137 (ADR 0079): a signed-in account is told the shared sign-in's
// passkey pages when they're set (the combined deployment), and nobody
// else is: not a signed-out browser, not a standalone deployment.
func TestPasskeysInTheAccount(t *testing.T) {
	w := newWorld(t)
	w.svc.cfg.Passkeys = PasskeyURLs(mustURL(t, "http://auth.example.test:9000"), mustURL(t, w.app.URL))
	if st := w.state(t); st.Passkeys != nil {
		t.Errorf("signed out: %+v", st.Passkeys)
	}
	if b, _ := io.ReadAll(w.do(t, "GET", AccountPath, "").Body); strings.Contains(string(b), "passkeys") {
		t.Errorf("signed out, the answer names passkeys: %s", b)
	}
	w.signIn(t, "/")
	st := w.state(t)
	if st.Passkeys == nil {
		t.Fatal("signed in: no passkeys")
	}
	if want := "http://auth.example.test:9000/if/flow/pagerarchive-passkey-setup/?return=" + url.QueryEscape(w.app.URL+"/passkeys"); st.Passkeys.Add != want {
		t.Errorf("add: %s, want %s", st.Passkeys.Add, want)
	}
	if want := "http://auth.example.test:9000/if/user/settings/credentials"; st.Passkeys.Manage != want {
		t.Errorf("manage: %s, want %s", st.Passkeys.Manage, want)
	}
}

func TestNoPasskeysStandalone(t *testing.T) {
	w := newWorld(t)
	w.signIn(t, "/")
	if st := w.state(t); st.Account == nil || st.Passkeys != nil {
		t.Errorf("standalone, signed in: %+v, passkeys %+v", st.Account, st.Passkeys)
	}
}
