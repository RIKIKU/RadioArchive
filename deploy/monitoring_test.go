package deploy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/RIKIKU/RadioArchive/internal/telemetry"
)

// The monitoring files (SPEC.md R91; ADR 0042), checked without a
// monitoring stack: CI's monitoring job loads them into PagerArchive's.

type ruleFile struct {
	APIVersion int `yaml:"apiVersion"`
	Groups     []struct {
		Name   string `yaml:"name"`
		Folder string `yaml:"folder"`
		Rules  []struct {
			UID       string `yaml:"uid"`
			Title     string `yaml:"title"`
			Condition string `yaml:"condition"`
			For       string `yaml:"for"`
			Data      []struct {
				RefID string `yaml:"refId"`
				Model struct {
					Expr       string `yaml:"expr"`
					Type       string `yaml:"type"`
					Expression string `yaml:"expression"`
					Conditions []struct {
						Evaluator struct {
							Params []float64 `yaml:"params"`
						} `yaml:"evaluator"`
					} `yaml:"conditions"`
				} `yaml:"model"`
			} `yaml:"data"`
			Labels      map[string]string `yaml:"labels"`
			Annotations map[string]string `yaml:"annotations"`
		} `yaml:"rules"`
	} `yaml:"groups"`
}

var metricName = regexp.MustCompile(`radioarchive_[a-z0-9_]+`)

// mathRef is a node a Grafana math expression names: $name or ${name}.
var mathRef = regexp.MustCompile(`\$\{?([A-Za-z0-9_]+)\}?`)

// exported says whether a name in a query is one the API exports.
func exported(name string) bool {
	for _, d := range telemetry.All {
		if name == d.Name || (d.Type == telemetry.Histogram && slices.Contains(
			[]string{d.Name + "_bucket", d.Name + "_sum", d.Name + "_count"}, name)) {
			return true
		}
	}
	return false
}

func checkQuery(t *testing.T, where, expr string) {
	t.Helper()
	if !strings.Contains(expr, `job="radioarchive"`) {
		t.Errorf("%s: the query doesn't say job=\"radioarchive\", so another app's series could match: %s", where, expr)
	}
	for _, n := range metricName.FindAllString(expr, -1) {
		if !exported(n) {
			t.Errorf("%s: %s isn't a metric the API exports (internal/telemetry/names.go)", where, n)
		}
	}
}

// TestAlertRules: R91's rules, each with its threshold in params, in a
// folder and group of their own, with UIDs of their own, querying only
// metrics the API exports.
func TestAlertRules(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("monitoring", "alerts.d", "radioarchive.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var f ruleFile
	if err := yaml.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if f.APIVersion != 1 || len(f.Groups) != 1 || f.Groups[0].Folder != "RadioArchive" || f.Groups[0].Name != "RadioArchive" {
		t.Fatalf("want one group RadioArchive in folder RadioArchive: %+v", f.Groups)
	}
	want := []string{"ra-recorder-disconnected", "ra-recorder-deaf", "ra-recorder-quiet", "ra-unattached-calls",
		"ra-recording-missing", "ra-live-delay", "ra-recordings-disk", "ra-retention-shortened",
		"ra-recordings-volume-full", "ra-client-queue", "ra-recorder-client-out-of-date", "ra-api-unreachable",
		"ra-backup-failing", "ra-radio-full", "ra-upgrade-failed"}
	var got []string
	for _, r := range f.Groups[0].Rules {
		got = append(got, r.UID)
		// Each threshold has its value as one param. The condition is a
		// threshold, or math combining only thresholds (ra-live-delay).
		thresholds := map[string]bool{}
		condType, condExpr := "", ""
		for _, d := range r.Data {
			if d.Model.Expr != "" {
				checkQuery(t, r.UID, d.Model.Expr)
			}
			if d.Model.Type == "threshold" {
				thresholds[d.RefID] = true
				params := 0
				for _, c := range d.Model.Conditions {
					params += len(c.Evaluator.Params)
				}
				if params != 1 {
					t.Errorf("%s: threshold %s has %d params, want its value as one", r.UID, d.RefID, params)
				}
			}
			if d.RefID == r.Condition {
				condType, condExpr = d.Model.Type, d.Model.Expression
			}
		}
		switch condType {
		case "threshold":
		case "math":
			refs := mathRef.FindAllStringSubmatch(condExpr, -1)
			for _, m := range refs {
				if !thresholds[m[1]] {
					t.Errorf("%s: its condition %q uses %s, which isn't a threshold", r.UID, condExpr, m[1])
				}
			}
			if len(refs) < 2 {
				t.Errorf("%s: its condition %q combines %d thresholds", r.UID, condExpr, len(refs))
			}
		default:
			t.Errorf("%s: its condition %q is a %q, want a threshold or math over thresholds", r.UID, r.Condition, condType)
		}
		if r.Labels["app"] != "radioarchive" || r.Annotations["summary"] == "" || r.Annotations["description"] == "" {
			t.Errorf("%s: labels %v, annotations %v", r.UID, r.Labels, r.Annotations)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("rules %v, want R91's %v", got, want)
	}
	// R91's times.
	fors := map[string]string{}
	for _, r := range f.Groups[0].Rules {
		fors[r.UID] = r.For
	}
	for uid, d := range map[string]string{"ra-recorder-disconnected": "2m", "ra-recorder-deaf": "2m", "ra-live-delay": "5m", "ra-radio-full": "10m"} {
		if fors[uid] != d {
			t.Errorf("%s waits %q, want %s (R91)", uid, fors[uid], d)
		}
	}
}

// TestLiveDelayNeedsLateCalls: R91's live delay alert fires on p95 over
// R38's 2 s only with at least 5 calls over 2 s in its window, so one slow
// call on a quiet night doesn't page anyone. The late calls are counted at
// the histogram bucket the p95 threshold names, so the two can't drift.
func TestLiveDelayNeedsLateCalls(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("monitoring", "alerts.d", "radioarchive.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var f ruleFile
	if err := yaml.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.Groups[0].Rules {
		if r.UID != "ra-live-delay" {
			continue
		}
		nodes := map[string]string{}
		params := map[string][]float64{}
		for _, d := range r.Data {
			nodes[d.RefID] = d.Model.Expr + d.Model.Expression
			for _, c := range d.Model.Conditions {
				params[d.RefID] = append(params[d.RefID], c.Evaluator.Params...)
			}
		}
		if !slices.Equal(params["slow"], []float64{2}) || nodes["slow"] != "p95" {
			t.Errorf("slow: %v over %q, want p95 > 2 (R38)", params["slow"], nodes["slow"])
		}
		if !slices.Equal(params["enough"], []float64{4}) || nodes["enough"] != "late" {
			t.Errorf("enough: %v over %q, want late > 4", params["enough"], nodes["enough"])
		}
		if !strings.Contains(nodes["p95"], "histogram_quantile(0.95,") {
			t.Errorf("p95: %q", nodes["p95"])
		}
		if !strings.Contains(nodes["late"], `le="2"`) || !strings.Contains(nodes["late"], "radioarchive_live_delay_seconds_count") {
			t.Errorf("late: %q, want all calls less those under the threshold's 2-second bucket", nodes["late"])
		}
		if r.Condition != "tripped" || nodes["tripped"] != "$slow && $enough" {
			t.Errorf("condition %q is %q, want $slow && $enough", r.Condition, nodes["tripped"])
		}
		if !strings.Contains(r.Annotations["summary"], "$values.p95.Value") {
			t.Errorf("summary %q doesn't give the p95", r.Annotations["summary"])
		}
		return
	}
	t.Fatal("no ra-live-delay rule")
}

// TestDashboards: each dashboard has a UID of its own and the radioarchive
// tag, and every panel queries only metrics the API exports.
func TestDashboards(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("monitoring", "dashboards.d", "RadioArchive", "*.json"))
	if err != nil || len(files) < 3 {
		t.Fatalf("dashboards: %v %v", files, err)
	}
	uids := map[string]bool{}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var d struct {
			UID    string   `json:"uid"`
			Title  string   `json:"title"`
			Tags   []string `json:"tags"`
			Panels []struct {
				ID      int    `json:"id"`
				Title   string `json:"title"`
				Targets []struct {
					Expr string `json:"expr"`
				} `json:"targets"`
			} `json:"panels"`
		}
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if !strings.HasPrefix(d.UID, "ra-") || uids[d.UID] || !slices.Contains(d.Tags, "radioarchive") {
			t.Errorf("%s: uid %q, tags %v", file, d.UID, d.Tags)
		}
		uids[d.UID] = true
		ids := map[int]bool{}
		for _, p := range d.Panels {
			if ids[p.ID] || len(p.Targets) == 0 {
				t.Errorf("%s: panel %d %q", file, p.ID, p.Title)
			}
			ids[p.ID] = true
			for _, tg := range p.Targets {
				checkQuery(t, d.UID+"/"+p.Title, tg.Expr)
			}
		}
	}
}

// TestAlloySnippet scrapes the API's alias with the token file beside it.
func TestAlloySnippet(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("monitoring", "alloy.d", "radioarchive.alloy"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"radioarchive:8080"`, `"/etc/alloy/include/radioarchive-metrics-token"`, `job_name         = "radioarchive"`,
		"prometheus.remote_write.prometheus.receiver", `metrics_path     = "/metrics"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("radioarchive.alloy has no %s", want)
		}
	}
}

// block is the body of the snippet's component kind "label", up to its
// closing brace at the start of a line.
func block(t *testing.T, src, kind, label string) string {
	t.Helper()
	head := kind + ` "` + label + `" {` + "\n"
	i := strings.Index(src, head)
	if i < 0 {
		t.Fatalf("radioarchive.alloy has no %s", strings.TrimSuffix(head, " {\n"))
	}
	body := src[i+len(head):]
	end := strings.Index(body, "\n}\n")
	if end < 0 {
		t.Fatalf("%s %q doesn't end", kind, label)
	}
	return body[:end]
}

var keepKeys = regexp.MustCompile("`" + `keep_keys\((resource|log)\.attributes, (\[[^\]]*\])\)` + "`")

// TestAlloyReceptionPipeline (R128, ADR 0073): the snippet's own OTLP
// receiver on 4319, an allowlist keeping exactly service.name and the
// reception record's seven attributes (internal/telemetry), and the stack's
// Loki exporter after it. Every component's label starts "radioarchive",
// since it shares one configuration with the stack's.
func TestAlloyReceptionPipeline(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("monitoring", "alloy.d", "radioarchive.alloy"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, m := range regexp.MustCompile(`(?m)^([a-z_.]+) "([^"]*)" \{`).FindAllStringSubmatch(src, -1) {
		if !strings.HasPrefix(m[2], "radioarchive") {
			t.Errorf("%s %q: its label doesn't start radioarchive", m[1], m[2])
		}
	}

	recv := block(t, src, "otelcol.receiver.otlp", "radioarchive")
	if !strings.Contains(recv, `endpoint = "0.0.0.0:4319"`) || strings.Contains(recv, "grpc") {
		t.Errorf("the receiver isn't OTLP/HTTP on 4319 alone:\n%s", recv)
	}
	if !regexp.MustCompile(`logs\s*=\s*\[otelcol\.processor\.transform\.radioarchive_allowlist\.input\]`).MatchString(recv) ||
		strings.Contains(recv, "traces") || strings.Contains(recv, "metrics") {
		t.Errorf("the receiver doesn't send logs, and logs alone, to the allowlist:\n%s", recv)
	}

	tr := block(t, src, "otelcol.processor.transform", "radioarchive_allowlist")
	kept := map[string][]string{}
	for _, m := range keepKeys.FindAllStringSubmatch(tr, -1) {
		var keys []string
		if err := json.Unmarshal([]byte(m[2]), &keys); err != nil {
			t.Fatalf("keep_keys(%s.attributes, %s): %v", m[1], m[2], err)
		}
		kept[m[1]] = keys
	}
	if want := []string{"service.name"}; !slices.Equal(kept["resource"], want) {
		t.Errorf("resource attributes kept: %v; want %v", kept["resource"], want)
	}
	if !slices.Equal(kept["log"], telemetry.ReceptionKeys) {
		t.Errorf("log attributes kept: %v; want exactly %v", kept["log"], telemetry.ReceptionKeys)
	}
	if n := strings.Count(tr, "statements = ["); n != 2 {
		t.Errorf("%d statement lists; want the two keep_keys alone", n)
	}
	if !regexp.MustCompile(`logs\s*=\s*\[otelcol\.exporter\.otlphttp\.loki\.input\]`).MatchString(tr) {
		t.Errorf("the allowlist doesn't send to the stack's Loki exporter:\n%s", tr)
	}
}
