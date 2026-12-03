---
status: accepted (2026-12-04: the owner chose Loki in the shared monitoring stack over the calls table; the rest is the implementer's)
---

# 73. Each call's reception, in Loki

Date: 2026-12-04

The owner asked to keep each call's own quality numbers with the call, "so a recording that sounds odd can be checked against them" ([#235](https://github.com/RIKIKU/RadioArchive/issues/235)). Many decode errors mean reception (signal, interference, overload). None means the noise was in the transmission itself (wind, sirens, engines, the microphone), which decodes cleanly. Since ADR 0069 the recorder plugin sends those numbers with every call it concludes with a recording, and the server only adds them to Prometheus's totals and histograms. Those say how a recorder hears, but nothing about one call. This is R128.

The owner weighed two homes for them: columns on the calls table, or the shared monitoring stack. They chose the monitoring stack's Loki. The numbers are for admins chasing a sound, never for listeners, and the monitoring stack is where admins already look at how recorders hear.

## Summary

| Part | Choice |
|---|---|
| **What** | One **reception record** a call: an OTLP log record, body `call reception`, resource `service.name` `radioarchive`, with seven attributes: `radioarchive.call_id` (the call's ID, as its link has it), `radioarchive.recorder` (the recorder's name, as admins gave it), `radioarchive.short_name` (the system's shortName), and the integers `radioarchive.decode_errors`, `radioarchive.spikes`, `radioarchive.audio_ms` and `radioarchive.freq_error_hz`. Timed at the call's end, by the recorder's clock. The names are in one place, `internal/telemetry/reception.go` |
| **Which calls** | A call admitted on the live connection whose `call_end` carries a valid quality (ADR 0069), and whose row is still there when it ends. None for a call refused at its start (no row to link from), withdrawn (ADR 0053: no quality), whose patch became ignored as it ended (refused then), with no quality (a client or plugin before ADR 0069), with a bad one, or whose `call_end` was lost with the connection |
| **Never in it** | A talkgroup, a unit, a frequency, a patch or anything of a listener's. A hidden talkgroup's call has one too: it says nothing of the talkgroup, and Grafana is for admins only (ADR 0040) |
| **The exporter** | `internal/otlplog`, hand-rolled: OTLP/HTTP with JSON to `OTLP_LOGS_ENDPOINT`. A queue of 1,024 records, sent in batches of up to 128 at least every 2 seconds, with a 10-second timeout. `Emit` never blocks the live connection: a full queue drops the record. A batch the endpoint refuses, or that can't reach it, is lost, not retried. Sent, dropped and failed are counted in `radioarchive_reception_records_total{result}`. What's queued when the API stops is sent once more |
| **Off by default** | No `OTLP_LOGS_ENDPOINT`, no exporter: nothing is queued or sent. A value that isn't an absolute `http` or `https` URL, or that holds a user or password, stops the API at start |
| **The monitoring stack's side** | `deploy/monitoring/alloy.d/radioarchive.alloy` gains a pipeline of RadioArchive's own: `otelcol.receiver.otlp "radioarchive"` (HTTP on `0.0.0.0:4319`, never published, reached as `http://alloy:4319/v1/logs` on the `monitoring` network); `otelcol.processor.transform "radioarchive_allowlist"`, keeping exactly `service.name` on the resource and the seven attributes on the record; then the stack's own `otelcol.exporter.otlphttp.loki`. Loki keeps `service.name` as the `service_name` label and each attribute as structured metadata, dots made underscores (`radioarchive_call_id`) |
| **Retention** | Loki's, the stack's setting: 7 days in PagerArchive's stack as released, where the radio keeps calls 30 by default (R88). A call older than that has no record to find, and its link opens Explore on nothing. Deleting a call doesn't delete its record. The record holds nothing a listener could be found by, and it goes with Loki's retention |
| **Where admins see it** | An ended call's card (`/calls/<ID>`) has **Reception in Grafana** for an admin, when `GRAFANA_URL` is set. It opens Grafana's Explore in a new tab, on the Loki data source (`GRAFANA_LOKI_DATASOURCE`, `loki` unless set), with `{service_name="radioarchive"} \| radioarchive_call_id="<ID>"` over the call's time: 5 minutes before its start to 30 minutes after its end. Not while the call is in progress (its record comes when it ends). Listeners see nothing, and a page shown to a listener never asks the admin API |
| **How the page knows** | `GET /api/v1/admin/me` gains `grafana` (`url`, `loki_datasource`) when `GRAFANA_URL` is set. The admin API checks every request, so only admins are ever told where Grafana is. The page asks only when the account says admin, and only once |
| **No search or filter** | Not yet. Loki can query the records ("calls on this recorder with errors"), but nothing in the radio does |
| **The metrics** | ADR 0069's stay as they are: the per-recorder totals and histograms, for the dashboards and any alert. The records are per call, for one recording |

## How the numbers reach the server, and which call they belong to

The plugin's `call_end` carries the call's quality to the client, which sends it on its live `call_end` (ADR 0069). The client always sends `call_start` before `call_end` on the socket (`call_start` again for live calls when it reconnects), and the recording's upload only after the live `call_end`. The server's `call_start` admits the call, creating its row or finding the one an earlier socket made, and keeps the row's ID for the socket. So `call_end` finds the call it belongs to by its identity on the socket (R2's recorder, `sys_num`, `call_num`, `start_time`). The record's call ID is that row's. `call_end`'s update of the row says whether the row is still there; a call deleted meanwhile sends nothing. A live `call_end` sent while the client is disconnected is lost, and so is the call's record. That is a gap in the records, not in the archive.

## Compatibility

- **Clients and plugins.** Nothing changes on the wire. A recorder client and plugin that send each call's quality (RadioArchive 0.10.0 and later, plugin 0.3.0) are all it needs. An older one sends no quality, and its calls have no records.
- **The monitoring stack.** The pipeline needs only the stack's `otelcol.exporter.otlphttp.loki`, which PagerArchive's stack has in v1.23.0, the release CI checks against. It doesn't use or change the stack's own allowlist, so neither app's keys need the other's.
- **No stack.** Leave `OTLP_LOGS_ENDPOINT` unset. Leave `GRAFANA_URL` unset and no link shows.

## Why these choices

| Considered | Chosen instead because |
|---|---|
| Columns on the calls table, shown to admins on the call | The owner's call: the numbers are for admins and belong with the rest of what admins see of reception, in the monitoring stack. Nothing in the radio needs them, no migration, and listeners' data stays apart from monitoring |
| The OpenTelemetry SDK | One kind of record doesn't need it. It would add packages to the binary and goroutines and buffers to a process under a 256 MB budget (section 7; ADR 0040). The hand-rolled exporter is a channel, a timer and one JSON encoder |
| The stack's own OTLP receiver and allowlist | Then every key an app sends would have to be in the other app's allowlist and its releases. A receiver of RadioArchive's own, in RadioArchive's own snippet, keeps each app's allowlist its own |
| Retrying failed batches | They'd pile up behind an endpoint that's down, in a process with a memory budget. A lost record loses one call's numbers for admins; the metrics still count them |
| Blocking `call_end` until the record is sent | Never: the live connection carries every listener's audio |
| The record for refused calls too | It has no call to link from: a refused call has no row and no ID anyone can open. The metrics still count its quality (ADR 0069) |
| Linking from Recent calls or the conversation view too | One place is enough to start, and the call's card is where a call's details are |
| The Grafana URL in the page itself, as `PAGERARCHIVE_URL` is | Listeners would be told where the deployment's Grafana is. Only admins need it, and the admin API answers only admins |
| Search and filters ("calls with errors") | Not asked for yet. Loki can answer them in Explore |

## Memory

A reception record in the queue is about 500 bytes (seven attributes, their keys shared constants). A full queue is about half a megabyte. A batch's JSON is about 80 KB. The exporter is one goroutine and an HTTP client. With no endpoint, it costs nothing.

## How each choice is verified

- `internal/otlplog`: the OTLP/JSON shape (integers and timestamps as strings, severity INFO, the resource's `service.name`); batches against a fake endpoint (10 records in 4, 4 and 2); a stuck endpoint fills the queue and `Emit` drops and counts the rest without blocking; a refused batch and an unreachable endpoint are counted failed and not sent again; the queue is flushed at the stop; a nil exporter takes records and does nothing; the counts on `/metrics` through the allowlist.
- `internal/server`: `TestIntegrationReceptionRecords`: an admitted call's record holds exactly the seven attributes with its row's ID, the recorder's name and `ex`, timed at its end, and a hidden talkgroup's call has one too. A call with no quality, a bad quality, a refused call, a withdrawn one, one whose patch became ignored, and a `call_end` for a call the socket never started get none. `TestIntegrationReceptionToOTLP`: through the real exporter to a fake OTLP endpoint, the record arrives as OTLP/JSON and is counted sent. `TestAdminMeGrafana`: an admin is told where Grafana is, and only when it's set; someone signed out gets 401 and nothing of it.
- `cmd/radioarchive`: off without `OTLP_LOGS_ENDPOINT`; bad endpoints and Grafana URLs stop the API.
- `deploy/monitoring_test.go`: the receiver is OTLP/HTTP on 4319 sending logs alone to the allowlist; the allowlist keeps exactly `service.name` and `telemetry.ReceptionKeys`; it sends to the stack's Loki exporter; every component's label starts `radioarchive`.
- CI's monitoring job: a record sent to the stack's Alloy on 4319, with an extra resource and record attribute, is found in Loki by the link's query, with the seven attributes and without the extras.
- The browser tests (`web/tests/reception.spec.ts`): an admin's ended call links to Explore on Loki with the call's query and time range; an in-progress call has no link; a listener, signed in or not, sees none and their pages never ask the admin API; with no Grafana in the admin API's answer, an admin sees none either; axe in both looks and themes, at phone and desktop widths.

## Consequences

- R128 is new. R90 gains the reception records, and ADR 0040's "No traces, no OTLP" has this one exception.
- ADR 0042 calls the monitoring stack what it is: a shared site service, not PagerArchive's. It's renamed "Alerts and dashboards in the shared monitoring stack".
- To use it, a deployment copies `radioarchive.alloy` again, restarts the stack's Alloy, and sets `OTLP_LOGS_ENDPOINT` and `GRAFANA_URL` (`docs/deploy.md`, "Monitoring"). Recorder hosts need nothing new.
