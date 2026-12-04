// Package otlplog sends log records to an OTLP/HTTP endpoint, as JSON to
// its /v1/logs (ADR 0073). It is hand-rolled, not the OpenTelemetry SDK:
// the API sends one kind of record, and the SDK would add more to the
// binary and its memory than the 256 MB budget (section 7; ADR 0040)
// should spend on it.
//
// Emit never blocks and never fails: a record goes into a bounded queue,
// or is dropped and counted when the queue is full. Run sends the queue in
// batches. A batch the endpoint refuses, or that can't reach it, is
// counted as failed and not sent again: the records are a convenience for
// admins, never the archive, and a retry would only pile up behind an
// endpoint that's down.
package otlplog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/RIKIKU/RadioArchive/internal/telemetry"
)

// Defaults. A full queue of reception records is about half a megabyte.
const (
	DefaultQueue   = 1024
	DefaultBatch   = 128
	DefaultEvery   = 2 * time.Second
	DefaultTimeout = 10 * time.Second
)

// Config is an exporter's settings.
type Config struct {
	// Endpoint is the full URL records are POSTed to, such as
	// http://alloy:4319/v1/logs. http or https.
	Endpoint string
	// Service is the resource's service.name.
	Service string
	// Metric counts the records sent, dropped and failed, by result.
	// Optional.
	Metric *telemetry.Desc
	// Queue is how many records wait at most (DefaultQueue); Batch, how
	// many go in one request at most (DefaultBatch); Every, how long a
	// record waits at most before its batch is sent (DefaultEvery);
	// Timeout, how long a request may take (DefaultTimeout).
	Queue   int
	Batch   int
	Every   time.Duration
	Timeout time.Duration
	// Client sends the requests (a client of its own with Timeout when
	// nil).
	Client *http.Client
	// Now is the clock records are observed by (time.Now when nil).
	Now func() time.Time
}

// Attr is a record's attribute: a string or an integer.
type Attr struct {
	Key   string
	Str   string
	Int   int64
	IsInt bool
}

// String is a string attribute.
func String(key, v string) Attr { return Attr{Key: key, Str: v} }

// Int is an integer attribute.
func Int(key string, v int64) Attr { return Attr{Key: key, Int: v, IsInt: true} }

// Record is one log record.
type Record struct {
	Time  time.Time
	Body  string
	Attrs []Attr
}

// Exporter queues records and sends them in batches.
type Exporter struct {
	cfg                   Config
	q                     chan Record
	sent, dropped, failed atomic.Uint64
}

// CheckEndpoint says whether an endpoint is an absolute http or https URL.
func CheckEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%q isn't an http or https URL, like http://alloy:4319/v1/logs", endpoint)
	}
	if u.User != nil {
		return fmt.Errorf("%q holds a user or password: the endpoint takes none", endpoint)
	}
	return nil
}

// New returns an exporter for cfg. Run sends what it queues.
func New(cfg Config) (*Exporter, error) {
	if err := CheckEndpoint(cfg.Endpoint); err != nil {
		return nil, err
	}
	if cfg.Service == "" {
		return nil, errors.New("otlplog: no service name")
	}
	if cfg.Queue <= 0 {
		cfg.Queue = DefaultQueue
	}
	if cfg.Batch <= 0 {
		cfg.Batch = DefaultBatch
	}
	if cfg.Every <= 0 {
		cfg.Every = DefaultEvery
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: cfg.Timeout}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Exporter{cfg: cfg, q: make(chan Record, cfg.Queue)}, nil
}

// Emit queues a record, or drops and counts it when the queue is full. It
// never blocks. A nil exporter (none configured) takes nothing.
func (e *Exporter) Emit(r Record) {
	if e == nil {
		return
	}
	select {
	case e.q <- r:
	default:
		e.dropped.Add(1)
	}
}

// Counts are the records sent, dropped and failed since the start.
func (e *Exporter) Counts() (sent, dropped, failed uint64) {
	return e.sent.Load(), e.dropped.Load(), e.failed.Load()
}

// Collect writes the counts to the metric, when there is one.
func (e *Exporter) Collect(_ context.Context, w *telemetry.Writer) {
	if e.cfg.Metric == nil {
		return
	}
	w.Set(e.cfg.Metric, float64(e.sent.Load()), "sent")
	w.Set(e.cfg.Metric, float64(e.dropped.Load()), "dropped")
	w.Set(e.cfg.Metric, float64(e.failed.Load()), "failed")
}

// Run sends queued records until ctx ends: a batch once it's full, or once
// its first record has waited Every. What's queued when ctx ends is sent
// once more, with Timeout to do it in.
func (e *Exporter) Run(ctx context.Context) {
	batch := make([]Record, 0, e.cfg.Batch)
	timer := time.NewTimer(e.cfg.Every)
	timer.Stop()
	flush := func(ctx context.Context) {
		if len(batch) > 0 {
			e.send(ctx, batch)
			clear(batch)
			batch = batch[:0]
		}
	}
	for {
		select {
		case <-ctx.Done():
			timer.Stop()
			last, cancel := context.WithTimeout(context.Background(), e.cfg.Timeout)
			defer cancel()
			for {
				select {
				case r := <-e.q:
					batch = append(batch, r)
					if len(batch) == e.cfg.Batch {
						flush(last)
					}
				default:
					flush(last)
					return
				}
			}
		case r := <-e.q:
			if len(batch) == 0 {
				timer.Reset(e.cfg.Every)
			}
			batch = append(batch, r)
			if len(batch) == e.cfg.Batch {
				timer.Stop()
				flush(ctx)
			}
		case <-timer.C:
			flush(ctx)
		}
	}
}

func (e *Exporter) send(ctx context.Context, batch []Record) {
	body, err := Encode(e.cfg.Service, e.cfg.Now(), batch)
	if err == nil {
		err = e.post(ctx, body)
	}
	if err != nil {
		e.failed.Add(uint64(len(batch)))
		return
	}
	e.sent.Add(uint64(len(batch)))
}

func (e *Exporter) post(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.cfg.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("otlplog: %s answered %d", e.cfg.Endpoint, resp.StatusCode)
	}
	return nil
}

// The OTLP/JSON shapes (opentelemetry-proto's logs, in proto3's JSON
// mapping: 64-bit integers and timestamps as strings).
type (
	exportRequest struct {
		ResourceLogs []resourceLogs `json:"resourceLogs"`
	}
	resourceLogs struct {
		Resource  resource    `json:"resource"`
		ScopeLogs []scopeLogs `json:"scopeLogs"`
	}
	resource struct {
		Attributes []keyValue `json:"attributes"`
	}
	scopeLogs struct {
		Scope      scope       `json:"scope"`
		LogRecords []logRecord `json:"logRecords"`
	}
	scope struct {
		Name string `json:"name"`
	}
	logRecord struct {
		TimeUnixNano         string     `json:"timeUnixNano"`
		ObservedTimeUnixNano string     `json:"observedTimeUnixNano"`
		SeverityNumber       int        `json:"severityNumber"`
		SeverityText         string     `json:"severityText"`
		Body                 anyValue   `json:"body"`
		Attributes           []keyValue `json:"attributes"`
	}
	keyValue struct {
		Key   string   `json:"key"`
		Value anyValue `json:"value"`
	}
	anyValue struct {
		StringValue *string `json:"stringValue,omitempty"`
		IntValue    *string `json:"intValue,omitempty"`
	}
)

// severityInfo is OTLP's SEVERITY_NUMBER_INFO.
const severityInfo = 9

func str(s string) anyValue { return anyValue{StringValue: &s} }

func nanos(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

// Encode is one OTLP/JSON export request holding records, each at its
// Time and observed at observed, from service.
func Encode(service string, observed time.Time, records []Record) ([]byte, error) {
	out := make([]logRecord, 0, len(records))
	for _, r := range records {
		attrs := make([]keyValue, 0, len(r.Attrs))
		for _, a := range r.Attrs {
			v := str(a.Str)
			if a.IsInt {
				n := strconv.FormatInt(a.Int, 10)
				v = anyValue{IntValue: &n}
			}
			attrs = append(attrs, keyValue{Key: a.Key, Value: v})
		}
		out = append(out, logRecord{TimeUnixNano: nanos(r.Time), ObservedTimeUnixNano: nanos(observed),
			SeverityNumber: severityInfo, SeverityText: "INFO", Body: str(r.Body), Attributes: attrs})
	}
	return json.Marshal(exportRequest{ResourceLogs: []resourceLogs{{
		Resource:  resource{Attributes: []keyValue{{Key: "service.name", Value: str(service)}}},
		ScopeLogs: []scopeLogs{{Scope: scope{Name: service}, LogRecords: out}},
	}}})
}
