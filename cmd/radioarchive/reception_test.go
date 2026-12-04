package main

import (
	"strings"
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/server"
)

// TestReceptionFromEnv (R128, ADR 0073): reception records are off unless
// OTLP_LOGS_ENDPOINT names an http or https URL.
func TestReceptionFromEnv(t *testing.T) {
	if e, err := receptionFromEnv(environ{}.get); err != nil || e != nil {
		t.Errorf("unset: %v, %v; want none, off", e, err)
	}
	if e, err := receptionFromEnv(environ{"OTLP_LOGS_ENDPOINT": " http://alloy:4319/v1/logs "}.get); err != nil || e == nil {
		t.Errorf("set: %v, %v", e, err)
	}
	for _, bad := range []string{"alloy:4319", "ftp://alloy/v1/logs", "http://user:pw@alloy:4319/v1/logs"} {
		if _, err := receptionFromEnv(environ{"OTLP_LOGS_ENDPOINT": bad}.get); err == nil || !strings.Contains(err.Error(), "OTLP_LOGS_ENDPOINT") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// TestGrafanaFromEnv (ADR 0073): no link unless GRAFANA_URL is set; its
// trailing slash goes; the Loki data source is loki unless set.
func TestGrafanaFromEnv(t *testing.T) {
	for _, c := range []struct {
		env  environ
		want server.Grafana
	}{
		{environ{}, server.Grafana{}},
		{environ{"GRAFANA_LOKI_DATASOURCE": "other"}, server.Grafana{}},
		{environ{"GRAFANA_URL": "https://grafana.example.test/"}, server.Grafana{URL: "https://grafana.example.test", LokiDatasource: "loki"}},
		{environ{"GRAFANA_URL": "https://example.test/grafana", "GRAFANA_LOKI_DATASOURCE": "logs_1"},
			server.Grafana{URL: "https://example.test/grafana", LokiDatasource: "logs_1"}},
	} {
		got, err := grafanaFromEnv(c.env.get)
		if err != nil || got != c.want {
			t.Errorf("%v: %+v, %v; want %+v", c.env, got, err, c.want)
		}
	}
	for _, bad := range []environ{
		{"GRAFANA_URL": "grafana.example.test"},
		{"GRAFANA_URL": "javascript:alert(1)"},
		{"GRAFANA_URL": "https://grafana.example.test/?orgId=1"},
		{"GRAFANA_URL": "https://grafana.example.test", "GRAFANA_LOKI_DATASOURCE": "lo ki"},
	} {
		if _, err := grafanaFromEnv(bad.get); err == nil {
			t.Errorf("%v taken", bad)
		}
	}
	// Through the operations, as serve reads them.
	if ops, err := operationsFromEnv(environ{"GRAFANA_URL": "https://grafana.example.test"}.get); err != nil || ops.grafana.URL != "https://grafana.example.test" {
		t.Errorf("operations: %+v, %v", ops.grafana, err)
	}
}
