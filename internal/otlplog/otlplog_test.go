package otlplog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/telemetry"
)

// TestEncode: the OTLP/JSON shape, in proto3's JSON mapping: the resource's
// service.name, the body, string and integer attributes (integers and
// timestamps as strings), and severity INFO.
func TestEncode(t *testing.T) {
	at := time.Unix(1764000000, 5)
	b, err := Encode("radioarchive", time.Unix(1764000001, 0), []Record{{Time: at, Body: "call reception",
		Attrs: []Attr{String("radioarchive.call_id", "abc"), Int("radioarchive.freq_error_hz", -110)}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"radioarchive"}}]},` +
		`"scopeLogs":[{"scope":{"name":"radioarchive"},"logRecords":[{"timeUnixNano":"1764000000000000005",` +
		`"observedTimeUnixNano":"1764000001000000000","severityNumber":9,"severityText":"INFO",` +
		`"body":{"stringValue":"call reception"},"attributes":[{"key":"radioarchive.call_id","value":{"stringValue":"abc"}},` +
		`{"key":"radioarchive.freq_error_hz","value":{"intValue":"-110"}}]}]}]}]}`
	if string(b) != want {
		t.Errorf("got\n%s\nwant\n%s", b, want)
	}
}

func TestCheckEndpoint(t *testing.T) {
	for _, ok := range []string{"http://alloy:4319/v1/logs", "https://otel.example.test/v1/logs"} {
		if err := CheckEndpoint(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "alloy:4319", "ftp://alloy/v1/logs", "http:///v1/logs", "http://u:p@alloy:4319/v1/logs"} {
		if err := CheckEndpoint(bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
}

// fakeOTLP is an OTLP/HTTP logs endpoint that keeps what it's sent, and
// answers with status (200 when 0).
type fakeOTLP struct {
	mu       sync.Mutex
	requests []exportRequest
	status   int
	block    chan struct{}
}

func (f *fakeOTLP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.block != nil {
		<-f.block
	}
	b, _ := io.ReadAll(r.Body)
	var req exportRequest
	if r.Method != http.MethodPost || r.URL.Path != "/v1/logs" || r.Header.Get("Content-Type") != "application/json" ||
		json.Unmarshal(b, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.requests = append(f.requests, req)
	status := f.status
	f.mu.Unlock()
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	_, _ = w.Write([]byte(`{}`))
}

func (f *fakeOTLP) records() (n, requests int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		n += len(r.ResourceLogs[0].ScopeLogs[0].LogRecords)
	}
	return n, len(f.requests)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func rec(i int) Record {
	return Record{Time: time.Now(), Body: "call reception", Attrs: []Attr{Int("n", int64(i))}}
}

// TestExporterBatches: records reach a fake endpoint in batches of at most
// Batch, a part batch once it has waited Every, and they're counted sent.
func TestExporterBatches(t *testing.T) {
	f := &fakeOTLP{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	e, err := New(Config{Endpoint: srv.URL + "/v1/logs", Service: "radioarchive", Batch: 4, Every: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.Run(ctx)
	for i := range 10 {
		e.Emit(rec(i))
	}
	// Wait on the exporter's count, not the endpoint's: the endpoint keeps a
	// batch before it answers, and the exporter counts it sent only once the
	// answer is back, so the endpoint can hold all 10 while the count is
	// still 8 (#254). Once all 10 are counted, every request has been kept.
	waitFor(t, "10 records counted sent", func() bool {
		s, d, fl := e.Counts()
		return s+d+fl == 10
	})
	if s, d, fl := e.Counts(); s != 10 || d != 0 || fl != 0 {
		t.Errorf("counts: sent %d, dropped %d, failed %d", s, d, fl)
	}
	n, reqs := f.records()
	if n != 10 || reqs != 3 {
		t.Errorf("%d records in %d requests; want 10 in 3 (4, 4 and 2)", n, reqs)
	}
}

// TestExporterDropsWhenFull: with the endpoint stuck, the queue fills and
// Emit drops and counts the rest, without blocking.
func TestExporterDropsWhenFull(t *testing.T) {
	f := &fakeOTLP{block: make(chan struct{})}
	srv := httptest.NewServer(f)
	defer srv.Close()
	defer close(f.block)
	e, err := New(Config{Endpoint: srv.URL + "/v1/logs", Service: "radioarchive", Queue: 5, Batch: 1, Every: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.Run(ctx)
	// The first is taken off the queue and stuck in its request.
	e.Emit(rec(0))
	waitFor(t, "the first record taken", func() bool { return len(e.q) == 0 })
	done := make(chan struct{})
	go func() {
		for i := 1; i <= 20; i++ {
			e.Emit(rec(i))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Emit blocked on a full queue")
	}
	if _, d, _ := e.Counts(); d != 15 {
		t.Errorf("dropped %d; want 15 (20 emitted, 5 queued)", d)
	}
}

// TestExporterFailures: a refused batch and an unreachable endpoint are
// counted failed, and not sent again.
func TestExporterFailures(t *testing.T) {
	f := &fakeOTLP{status: http.StatusServiceUnavailable}
	srv := httptest.NewServer(f)
	defer srv.Close()
	e, err := New(Config{Endpoint: srv.URL + "/v1/logs", Service: "radioarchive", Batch: 2, Every: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.Run(ctx)
	e.Emit(rec(1))
	e.Emit(rec(2))
	waitFor(t, "the refused batch counted", func() bool { _, _, fl := e.Counts(); return fl == 2 })
	time.Sleep(20 * time.Millisecond)
	if _, reqs := f.records(); reqs != 1 {
		t.Errorf("a refused batch was sent %d times", reqs)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	url := gone.URL
	gone.Close()
	e2, err := New(Config{Endpoint: url + "/v1/logs", Service: "radioarchive", Every: time.Millisecond, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	go e2.Run(ctx)
	e2.Emit(rec(3))
	waitFor(t, "the unreachable send counted", func() bool { _, _, fl := e2.Counts(); return fl == 1 })
}

// TestExporterFlushesAtStop: what's queued when the API stops is sent.
func TestExporterFlushesAtStop(t *testing.T) {
	f := &fakeOTLP{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	e, err := New(Config{Endpoint: srv.URL + "/v1/logs", Service: "radioarchive", Every: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { e.Run(ctx); close(stopped) }()
	e.Emit(rec(1))
	e.Emit(rec(2))
	waitFor(t, "both taken", func() bool { return len(e.q) == 0 })
	cancel()
	<-stopped
	if n, _ := f.records(); n != 2 {
		t.Errorf("%d of 2 records sent at the stop", n)
	}
}

// TestNilExporter: none configured takes records and does nothing.
func TestNilExporter(t *testing.T) {
	var e *Exporter
	e.Emit(rec(1))
}

// TestExporterMetric: the counts, by result, through the allowlist.
func TestExporterMetric(t *testing.T) {
	e, err := New(Config{Endpoint: "http://alloy:4319/v1/logs", Service: "radioarchive", Metric: telemetry.ReceptionRecords, Queue: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.Emit(rec(1))
	e.Emit(rec(2))
	reg := telemetry.NewRegistry(telemetry.All)
	reg.Add(e)
	b := reg.Write(context.Background())
	for _, want := range []string{`radioarchive_reception_records_total{result="sent"} 0`,
		`radioarchive_reception_records_total{result="dropped"} 1`, `radioarchive_reception_records_total{result="failed"} 0`} {
		if !strings.Contains(string(b), want+"\n") {
			t.Errorf("no %s in\n%s", want, b)
		}
	}
}
