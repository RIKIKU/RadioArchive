package deploy

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The overlay beside PagerArchive (deploy/release/compose.combined.yaml;
// SPEC.md R105, ADR 0066), checked by Compose itself: `docker compose
// config` over the release's compose.yaml, as the host runs it.

type configNetwork struct {
	Aliases []string `json:"aliases"`
}

type configService struct {
	Image       string                    `json:"image"`
	Profiles    []string                  `json:"profiles"`
	Scale       *int                      `json:"scale"`
	Environment map[string]*string        `json:"environment"`
	Networks    map[string]*configNetwork `json:"networks"`
}

type composeConfig struct {
	Services map[string]configService `json:"services"`
	Networks map[string]struct {
		Name     string `json:"name"`
		External bool   `json:"external"`
	} `json:"networks"`
}

// The settings a standalone install's .env has.
var standaloneEnv = map[string]string{
	"APP_URL":                  "https://radio.example.test",
	"AUTHENTIK_URL":            "https://auth.example.test",
	"POSTGRES_PASSWORD":        "pg-secret",
	"AUTHENTIK_DB_PASSWORD":    "ak-db-secret",
	"AUTHENTIK_SECRET_KEY":     "ak-secret",
	"AUTHENTIK_ADMIN_EMAIL":    "authentik-admin@example.test",
	"AUTHENTIK_ADMIN_PASSWORD": "ak-admin",
	"AUTHENTIK_API_TOKEN":      "ak-token",
	"OIDC_CLIENT_SECRET":       "oidc-secret",
	"SMTP_HOST":                "smtp.example.test",
	"SMTP_FROM":                "radio@example.test",
}

// What the radio's .env has beside PagerArchive (docs/deploy.md, "Beside
// PagerArchive: on its host"): its own settings, PagerArchive's Authentik,
// and the release's own Authentik's settings as unused values. compose.yaml
// asks for those whatever an overlay says: Compose interpolates each file,
// its required ${X:?} included, before merging, and for services that are
// off too.
var combinedEnv = map[string]string{
	"COMPOSE_FILE":             "compose.yaml:compose.combined.yaml",
	"APP_URL":                  "https://radio.example.test",
	"AUTHENTIK_URL":            "https://auth.example.test",
	"POSTGRES_PASSWORD":        "pg-secret",
	"OIDC_CLIENT_SECRET":       "oidc-secret",
	"PAGERARCHIVE_URL":         "https://pager.example.test",
	"AUTHENTIK_DB_PASSWORD":    "unused-1",
	"AUTHENTIK_SECRET_KEY":     "unused-2",
	"AUTHENTIK_ADMIN_EMAIL":    "unused@example.test",
	"AUTHENTIK_ADMIN_PASSWORD": "unused-3",
	"AUTHENTIK_API_TOKEN":      "unused-4",
	"SMTP_HOST":                "unused.example.test",
	"SMTP_FROM":                "unused@example.test",
}

// composeConfigOf runs `docker compose config` in deploy/release with only
// env's settings, never the caller's, and returns its model or its error.
func composeConfigOf(t *testing.T, env map[string]string, files ...string) (composeConfig, string, error) {
	t.Helper()
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("docker compose isn't available: %v", err)
		}
		t.Skipf("docker compose isn't available: %v", err)
	}
	args := []string{"compose"}
	for _, f := range files {
		args = append(args, "-f", f)
	}
	args = append(args, "config", "--format", "json")
	cmd := exec.Command("docker", args...)
	cmd.Dir = "release"
	// The run's environment, without anything Compose would read as a setting.
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "PATH" || k == "HOME" || k == "USERPROFILE" || k == "SystemRoot" || k == "TMP" || k == "TEMP" ||
			strings.HasPrefix(k, "DOCKER_") || k == "XDG_RUNTIME_DIR" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return composeConfig{}, stderr.String(), err
	}
	var c composeConfig
	if err := json.Unmarshal(out.Bytes(), &c); err != nil {
		t.Fatalf("docker compose config's JSON: %v", err)
	}
	return c, stderr.String(), nil
}

// onNetwork is the services joined to the network whose name (as Docker
// knows it) is name.
func onNetwork(c composeConfig, name string) []string {
	var on []string
	for s, svc := range c.Services {
		for key := range svc.Networks {
			if n, ok := c.Networks[key]; ok && n.Name == name {
				on = append(on, s)
			}
		}
	}
	sort.Strings(on)
	return on
}

func envOf(svc configService, key string) (string, bool) {
	v, ok := svc.Environment[key]
	if !ok || v == nil {
		return "", ok
	}
	return *v, true
}

// The names Authentik reaches its own database and services by: none of
// them may be on `archive` (PagerArchive's coordinator, 2026-11-30).
var authentiksNames = []string{"api", "db", "backup", "authentik-server", "authentik-worker"}

func TestCombinedOverlay(t *testing.T) {
	// By COMPOSE_FILE, as the host's .env names it.
	c, stderr, err := composeConfigOf(t, combinedEnv)
	if err != nil {
		t.Fatalf("compose.yaml with compose.combined.yaml and the combined settings doesn't load: %v\n%s", err, stderr)
	}

	for name := range c.Services {
		if strings.HasPrefix(name, "authentik-") {
			t.Errorf("%s is still active: PagerArchive's Authentik is used", name)
		}
	}
	for _, name := range []string{"api", "db", "backup"} {
		if _, ok := c.Services[name]; !ok {
			t.Errorf("%s is missing: the radio keeps its own database and backups (ADR 0066)", name)
		}
	}

	archive, ok := c.Networks["archive"]
	if !ok || archive.Name != "archive" || !archive.External {
		t.Errorf("the archive network is %+v, want the external network named archive", archive)
	}
	on := onNetwork(c, "archive")
	if len(on) != 1 || on[0] != "radioarchive-api" {
		t.Fatalf("on archive: %v, want only radioarchive-api", on)
	}
	fwd := c.Services["radioarchive-api"]
	for key, n := range fwd.Networks {
		if c.Networks[key].Name != "archive" || n == nil {
			continue
		}
		for _, a := range n.Aliases {
			if slices.Contains(authentiksNames, a) {
				t.Errorf("radioarchive-api has the alias %s on archive", a)
			}
		}
	}
	for _, name := range authentiksNames {
		if slices.Contains(on, name) {
			t.Errorf("%s is on archive", name)
		}
	}
	if !strings.Contains(fwd.Image, ":") || strings.HasSuffix(fwd.Image, ":latest") {
		t.Errorf("radioarchive-api's image %q isn't pinned", fwd.Image)
	}

	api := c.Services["api"]
	if v, _ := envOf(api, "AUTHENTIK_INTERNAL_URL"); v != "" {
		t.Errorf("the API reaches Authentik at %q, want AUTHENTIK_URL (empty AUTHENTIK_INTERNAL_URL)", v)
	}
	if v, _ := envOf(api, "PAGERARCHIVE_URL"); v != combinedEnv["PAGERARCHIVE_URL"] {
		t.Errorf("the API's PAGERARCHIVE_URL is %q", v)
	}
	if v, _ := envOf(c.Services["backup"], "BACKUP_AUTHENTIK"); v != "false" {
		t.Errorf("the backup's BACKUP_AUTHENTIK is %q, want false: the radio's authentik database is unused", v)
	}
	if v, _ := envOf(c.Services["db"], "AUTHENTIK_DB_PASSWORD"); v != "" {
		t.Errorf("the unused authentik role gets the password %q, want none", v)
	}
	// The forwarder reaches the API by an alias only the radio's network has.
	if n := api.Networks["default"]; n == nil || !slices.Contains(n.Aliases, "radioarchive-api-direct") {
		t.Errorf("the API's default network has no radioarchive-api-direct alias: %+v", n)
	}
}

// Standalone is as before: its own Authentik, every one of its settings
// needed, and nothing on archive.
func TestStandaloneUnchanged(t *testing.T) {
	c, stderr, err := composeConfigOf(t, standaloneEnv, "compose.yaml")
	if err != nil {
		t.Fatalf("the standalone compose.yaml doesn't load: %v\n%s", err, stderr)
	}
	var names []string
	for name := range c.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	if want := []string{"api", "authentik-server", "authentik-worker", "backup", "db"}; !slices.Equal(names, want) {
		t.Errorf("services %v, want %v", names, want)
	}
	for _, name := range []string{"authentik-server", "authentik-worker"} {
		s := c.Services[name]
		if s.Scale != nil || len(s.Profiles) != 0 {
			t.Errorf("%s: scale set %v, profiles %v; want neither", name, s.Scale != nil, s.Profiles)
		}
		if v, _ := envOf(s, "AUTHENTIK_SECRET_KEY"); v != standaloneEnv["AUTHENTIK_SECRET_KEY"] {
			t.Errorf("%s's AUTHENTIK_SECRET_KEY is %q", name, v)
		}
		if v, _ := envOf(s, "RA_BACKCHANNEL_LOGOUT_URL"); v != "http://api:8080/auth/backchannel-logout" {
			t.Errorf("%s's RA_BACKCHANNEL_LOGOUT_URL is %q", name, v)
		}
		// Its providers name its own sign-in flow, not the blueprint's
		// combined default (ADR 0078).
		if v, _ := envOf(s, "RA_AUTHENTICATION_FLOW"); v != "radioarchive-authentication" {
			t.Errorf("%s's RA_AUTHENTICATION_FLOW is %q", name, v)
		}
		// Its own Authentik, so its accounts service account may delete
		// users (ADR 0033, amended 2026-12-14); the combined deployment's
		// Authentik, PagerArchive's, never sets it.
		if v, _ := envOf(s, "RA_DELETE_USERS"); v != "true" {
			t.Errorf("%s's RA_DELETE_USERS is %q, want true", name, v)
		}
	}
	if v, _ := envOf(c.Services["api"], "AUTHENTIK_INTERNAL_URL"); v != "http://authentik-server:9000" {
		t.Errorf("the API reaches Authentik at %q", v)
	}
	if v, ok := envOf(c.Services["backup"], "BACKUP_AUTHENTIK"); ok {
		t.Errorf("the standalone backup has BACKUP_AUTHENTIK=%q: it backs up both databases", v)
	}
	if v, _ := envOf(c.Services["db"], "AUTHENTIK_DB_PASSWORD"); v != standaloneEnv["AUTHENTIK_DB_PASSWORD"] {
		t.Errorf("the db's AUTHENTIK_DB_PASSWORD is %q", v)
	}
	if on := onNetwork(c, "archive"); len(on) != 0 {
		t.Errorf("standalone, %v are on archive", on)
	}

	// Each of its own Authentik's settings is still needed, by name.
	for _, key := range []string{"AUTHENTIK_SECRET_KEY", "AUTHENTIK_DB_PASSWORD", "AUTHENTIK_ADMIN_EMAIL",
		"AUTHENTIK_ADMIN_PASSWORD", "AUTHENTIK_API_TOKEN", "SMTP_HOST", "SMTP_FROM", "POSTGRES_PASSWORD"} {
		env := map[string]string{}
		for k, v := range standaloneEnv {
			if k != key {
				env[k] = v
			}
		}
		if _, stderr, err := composeConfigOf(t, env, "compose.yaml"); err == nil || !strings.Contains(stderr, "set "+key+" in .env") {
			t.Errorf("without %s: %v, %q; want the error naming it", key, err, stderr)
		}
	}
}

// The overlay ships in the configuration archive (scripts/ci/release-assets.sh)
// at the path the docs' COMPOSE_FILE names.
func TestCombinedOverlayIsInTheArchive(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "scripts", "ci", "release-assets.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "deploy/release/compose.combined.yaml") {
		t.Error("release-assets.sh doesn't put deploy/release/compose.combined.yaml in the archive")
	}
	doc, err := os.ReadFile(filepath.Join("..", "docs", "deploy.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "COMPOSE_FILE=compose.yaml:deploy/release/compose.combined.yaml") {
		t.Error("docs/deploy.md doesn't name the overlay in COMPOSE_FILE")
	}
}
