---
status: accepted (2026-12-01, by the implementer; protocol choices are delegated)
---

# 67. Recorder host CPU and calls active

Date: 2026-12-01

The owner wants to know how much CPU a recorder host needs, so cheap boxes can be sized for more regional sites (owner, 2026-12-01). Every recorder should report its host's CPU, and Grafana should graph it against the number of calls that recorder is decoding at once. Recorders sit on remote networks, so nothing may depend on scraping each site: the numbers travel over the recorder client's existing live connection, and the server exports them on its existing `/metrics` (R90, ADR 0040), which the monitoring stack already scrapes as `job="radioarchive"`. This is R125.

## Summary

| Part | Choice |
|---|---|
| **Where it's read** | The recorder client, from `/proc/stat`, `/proc/loadavg`, `/proc/meminfo` and `/proc/cpuinfo`. In the client's container these show the whole host: they aren't namespaced, and the recorder host's compose file mounts nothing over them. The host is what a site buys, so that's what's wanted |
| **When** | Every heartbeat (every 5 s, ADR 0002). Reading four small files costs nothing next to the Opus encoding |
| **Client → server** | A `host` object in the existing `heartbeat` event. The live socket's protocol stays 1 |
| **CPU** | `cpu_busy_s` and `cpu_total_s`: cumulative seconds since the host booted, summed over every CPU, from the aggregate `cpu` line. Total is user + nice + system + idle + iowait + irq + softirq + steal (guest is already in user and nice); busy is total less idle and iowait. Seconds are jiffies / 100 (USER_HZ, fixed by the kernel ABI) |
| **The rest** | `cpus` (the `cpuN` lines), `load1`, `load5`, `load15`, `mem_total_bytes`, `mem_available_bytes` (MemTotal, MemAvailable) and `cpu_model` |
| **CPU model** | `/proc/cpuinfo`'s first `model name`, else `Model` (arm64 boards), else `Hardware`, read once at start and sent in every heartbeat, so a server that restarts or a socket that reconnects has it at once. The server makes it fit to be a label (printable, spaces collapsed, at most 100 bytes) and calls an empty one `unknown` |
| **Server metrics** | `radioarchive_recorder_host_cpu_seconds_total{recorder,mode="busy"\|"total"}` (counter), `radioarchive_recorder_host_cpus`, `radioarchive_recorder_host_load1`, `…_load5`, `…_load15`, `radioarchive_recorder_host_memory_bytes{recorder,kind="total"\|"available"}` and `radioarchive_recorder_host_info{recorder,cpu_model}` (always 1) |
| **Calls active** | `radioarchive_recorder_calls_active{recorder}`: calls started on the recorder's live connection and not yet ended, refused ones included (the decoder decodes them all the same). A call whose end was lost stops counting once nothing has been heard of it for a minute, the rule the live feed ends such a call by (`gate.LiveIdle`) |
| **Calls started** | `radioarchive_recorder_calls_started_total{recorder}`, new: nothing counted calls per recorder before. A `call_start` resent after a reconnect isn't counted again |
| **Disconnected** | The host series and calls active are written only while the recorder's client is connected (the host ones only once a heartbeat with a host has come), so they go stale when it disconnects, as the queue gauges do. Calls started stays |
| **Dashboard** | "Recorder hosts" (in the RadioArchive folder) beside the other three. Its table of cores busy by calls active is the sizing answer |

## The wire

```json
{"type": "heartbeat", "client_version": "0.9.0", "time_ms": 1764000005000,
 "plugin": {"last_heartbeat_ms": 1764000003000, "boot_id": 2899123456},
 "systems": [{"sys_num": 0, "short_name": "ex", "system_type": "p25", "decode_rate": 38.7}],
 "queue": {"count": 0, "oldest_age_s": 0},
 "udp": {"lost": 0, "malformed": 0, "patch_copies": 0},
 "host": {"cpu_busy_s": 141.0, "cpu_total_s": 956.0, "cpus": 4,
          "load1": 0.52, "load5": 0.61, "load15": 0.70,
          "mem_total_bytes": 8192000000, "mem_available_bytes": 5120000000,
          "cpu_model": "Example CPU 1000 @ 2.00GHz"}}
```

`host` is left out when the client can't read `/proc` (not Linux), and `cpu_model` when `/proc/cpuinfo` names none.

## Compatibility

- **A new client, an old server.** The server decodes the heartbeat with Go's `encoding/json`, which ignores unknown fields (ADR 0002: "Both ends ignore unknown fields and types"). The heartbeat works as before and the host is dropped.
- **An old client, a new server.** No `host`: the server exports no host series for that recorder, and everything else as before. Calls active and calls started come from events every client already sends, so they work with old clients too.
- **A bad `host`.** The server decodes `host` on its own. One that isn't an object of the right types, or has impossible values (no CPUs or more than 4,096, busy over total, available memory over total, a negative time or load), is dropped and counted in `radioarchive_recorder_protocol_events_total{kind="bad_heartbeats"}`; the rest of the heartbeat is taken and the socket stays open. It's only for the metrics, so it closes nothing, unlike a heartbeat that isn't one.

No protocol version changes, so neither side needs the other upgraded first. Host data appears for a recorder once both its client and the server are on a release with this ADR.

## Why these choices

| Considered | Chosen instead because |
|---|---|
| Scrape each recorder host's own exporter | Recorders are on remote networks, behind NAT; the client already holds a connection to the server |
| A new event type (`host_stats`) | The heartbeat already runs every 5 s on that socket and is per recorder. A field in it needs no new message handling at either end, and an old server ignores it just the same |
| Send a CPU percentage the client works out | Cumulative counters let Prometheus take any window with `rate()`, survive a missed heartbeat or scrape, and are what node_exporter does. A host reboot is a counter reset, which `rate()` handles |
| Jiffies on the wire | Seconds name their unit. Cores busy is shown as busy / total × CPUs, which is right whatever USER_HZ is |
| The container's own CPU (cgroup) | It would leave out the decoder, which is the load being sized; the host is what's bought |
| The CPU model once per connection | A server restart loses it until the next connection; sending ~40 bytes every 5 s costs nothing |
| Calls active counted only for admitted calls | The decoder spends the same CPU on a refused call (an unattached system, an ignored talkgroup), and sizing is about that CPU |
| A new rule for lost ends | The live feed already ends a call nothing has been heard of for a minute; the client stops a call's live audio after 30 s without packets. One rule, one constant |
| Counting by socket | A reconnect resends every live `call_start`; by recorder, they aren't new calls, and calls carry on across a quick reconnect |

## The dashboard

`deploy/monitoring/dashboards.d/RadioArchive/recorder-hosts.json`, provisioned as the others are (R91, ADR 0042; `docs/deploy.md`, "Monitoring"). It has a data source variable rather than a fixed data source, and a recorder variable.

- **Cores busy and calls active**, one graph per recorder: cores busy (`rate` of busy over `rate` of total, times CPUs, over 2 minutes) and the host's CPUs on the left axis, calls active on the right.
- **Cores busy by calls active (last 7 days)**: each minute's cores busy is filed under the calls the recorder was decoding then (averaged over the same 2 minutes, rounded), by `count_values` turning the call count into a label inside a 7-day subquery. Average, 95th percentile and minutes seen per recorder and number of calls. The step between rows is the cost of one more call at once; the 0 row is the idle host with the decoder running.
- **Hosts** (CPU model, CPUs, memory), **load average**, **memory** in use and total, and **calls started** per 5 minutes.

Panel queries use fixed windows (`[2m]`, `[7d:1m]`), not Grafana's `$__rate_interval` or `$__range`, because CI runs every panel's query straight against Prometheus (`scripts/ci/e2e-monitoring.sh`). The scrape is every 15 s, so 2 minutes holds eight samples.

## Consequences

- R125 is new; R90's list of metrics gains each recorder's host and calls active.
- Both the server and the recorder client need a release. Recorder clients are upgraded by hand (R86); until a recorder's client is, the dashboard shows its calls but not its host.
- No new alert: these are for sizing, not for waking anyone.
