package server_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/server"
)

// TestAdminMeGrafana (R128, ADR 0073): GET /api/v1/admin/me tells an admin
// where the monitoring stack's Grafana is, for their calls' links to their
// reception; with no GRAFANA_URL it says nothing of one, and someone who
// isn't an admin is told nothing at all.
func TestAdminMeGrafana(t *testing.T) {
	serve := func(g *server.Grafana) *httptest.Server {
		admin, err := server.NewAdmin(nil, slog.New(slog.DiscardHandler), testAdmin{}, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if g != nil {
			admin.WithGrafana(*g)
		}
		srv := httptest.NewServer(server.New(nil, slog.New(slog.DiscardHandler), server.WithAdmin(admin)))
		t.Cleanup(srv.Close)
		return srv
	}
	me := func(srv *httptest.Server, as string) (int, string) {
		req, _ := http.NewRequest("GET", srv.URL+server.AdminPath+"/me", nil)
		if as != "" {
			req.Header.Set("X-Test-Admin", as)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	on := serve(&server.Grafana{URL: "https://grafana.example.test", LokiDatasource: "loki"})
	code, b := me(on, "test admin")
	var got struct {
		Grafana *server.Grafana `json:"grafana"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(b), &got) != nil || got.Grafana == nil ||
		*got.Grafana != (server.Grafana{URL: "https://grafana.example.test", LokiDatasource: "loki"}) {
		t.Errorf("an admin's me with Grafana = %d %s", code, b)
	}
	if code, b := me(on, ""); code != http.StatusUnauthorized || strings.Contains(b, "grafana") {
		t.Errorf("signed out = %d %s; want 401 with nothing of Grafana", code, b)
	}

	off := serve(nil)
	if code, b := me(off, "test admin"); code != http.StatusOK || strings.Contains(b, "grafana") {
		t.Errorf("an admin's me without GRAFANA_URL = %d %s; want no grafana", code, b)
	}
}
