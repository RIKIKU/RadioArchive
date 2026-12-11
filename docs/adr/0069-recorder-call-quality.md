---
status: accepted (2026-12-02, by the implementer; protocol choices are delegated)
---

# 69. Recorder call quality

Date: 2026-12-02

The owner asked for more metrics from the recorder, "like signal strength" (owner, 2026-12-02). Recorder host sizing (R125, ADR 0067) says whether a host keeps up; this says how well the recorder hears: how cleanly it decodes each call, how far off frequency it's tuned, and which calls it never recorded at all. The numbers follow ADR 0067's path: the plugin, the client's live connection, the server's `/metrics`, the monitoring stack's existing scrape, and the **Recorders** dashboard. This is R126.

## What the pinned release gives

Read from the pinned recorder release's source (v5.2.1, `recorder/plugin/Dockerfile`), and checked against its own call JSON by the plugin CI test:

| Field | Filled for a trunked P25 call? | Used |
|---|---|---|
| `Call_Data_t.error_count`, `spike_count` | Yes: the sums of each kept transmission's counts. Errors are the bit errors the P25 decoder found in the call's voice frames and frame headers; a spike is a voice frame with more errors than the spread of the decoder's last 20 | Yes |
| `Call_Data_t.call_length_ms` | Yes: the kept transmissions' total length | Yes, as the call's audio |
| `Call_Data_t.freq_error` | Yes: the recorder's frequency-locked loop, read in Hz as the recorder stops | Yes |
| `Call_Data_t.signal`, `noise` | **No.** Only a conventional call's are measured (from its squelch); every trunked call keeps the "unset" value, 999 dBFS, and a trunked recorder's channel gives no power reading to replace it | No |
| Missed calls | No flag, but a state: a granted call the recorder couldn't find a recorder for stays `MONITORING` with no monitoring state, because `start_recorder` returns before setting one. A talkgroup whose priority asks for more recorders than are free gets `NO_RECORDER`; a frequency no source covers, `NO_SOURCE`. Every call it chose not to record has a state of its own (`UNKNOWN_TG`, `IGNORED_TG`, `ENCRYPTED`, `DUPLICATE`, `SUPERSEDED`) | Yes |
| Encrypted calls | `Call::get_encrypted()`, set from the grant or the talkgroup's mode | Yes |

So signal strength itself can't be had from this release for the trunked systems the plugin supports (P25 only, SPEC.md 6.1). The decode error rate is the measure of reception it does give: a weak or noisy signal shows as errors long before calls go missing.

## Summary

| Part | Choice |
|---|---|
| **Per call** | `call_end` (plugin → client) gains `quality`: `errors`, `spikes`, `audio_ms` and `freq_error_hz`, straight from `Call_Data_t`. The client puts it on its live `call_end` to the server. A call withdrawn (ADR 0053) or dropped as a patch copy has none |
| **Missed** | The plugin looks at every call the recorder lists in `calls_active`, which it calls right after each new grant with the call in the state `start_recorder` left, and in `call_start`. A `MONITORING` call with no monitoring state is missed for `no_recorder`, with `NO_RECORDER` for `priority`, with `NO_SOURCE` for `no_source`. Each call counts once (`recorder/plugin/quality.h`) |
| **Encrypted** | Each call the plugin sees encrypted, recorded or not, counts once |
| **Plugin → client** | Each heartbeat's system gains `calls_missed` (an object, every reason) and `calls_encrypted`: totals since the plugin started, so a lost heartbeat loses nothing. Plugin 0.3.0. The envelope stays version 1 |
| **Client → server** | The live `call_end` gains `quality`; each heartbeat system gains `calls_missed` and `calls_encrypted`. The client passes on only what's in range and reasons it knows. The live socket's protocol stays 1 |
| **Labels** | `recorder` and `short_name`, the system as the recorder names it, already a label of the decode rate. Never a talkgroup or a frequency: a recorder hears thousands of talkgroups, and which ones have errors or go missed says more than an operator dashboard needs |
| **Server metrics, per call** | `radioarchive_recorder_call_audio_seconds_total`, `radioarchive_recorder_call_decode_errors_total` and `radioarchive_recorder_call_spikes_total` (counters since the API started); `radioarchive_recorder_call_decode_error_rate` (histogram of each call's errors a second of audio, its first bucket 0 for clean calls) and `radioarchive_recorder_call_frequency_error_hz` (histogram, signed, -2,000 to 2,000 Hz). Refused calls count: the recorder decoded them all the same, as calls active counts them (ADR 0067) |
| **Server metrics, from the heartbeat** | `radioarchive_recorder_calls_missed_total{reason}` and `radioarchive_recorder_calls_encrypted_total`, the plugin's totals as they are: they reset when the plugin restarts, which `rate()` and `increase()` take as any counter reset. Written only while the client is connected, like the host series |
| **Dashboard** | Four panels on **Recorders**: decode errors a second of audio, calls decoded without an error, tuning error, and calls missed and encrypted |
| **No alert** | Error rates differ by site and antenna; a threshold would be a guess. The panels come first |

## The wire

Plugin → client, `call_end` (0x03), new field:

```json
"quality": {"errors": 12, "spikes": 3, "audio_ms": 5100, "freq_error_hz": -42}
```

Plugin → client, `heartbeat` (0x04), each system:

```json
{"sys_num": 0, "short_name": "ex", "system_type": "p25", "decode_rate": 38.7,
 "calls_missed": {"no_recorder": 4, "priority": 1, "no_source": 0},
 "calls_encrypted": 7}
```

Client → server: the same `quality` object on the live `call_end`, and the same two fields on each `heartbeat` system.

## Compatibility

- **An old plugin, a new client.** No `quality`, no counts: the client sends none, and the server exports nothing for that recorder's calls.
- **A new plugin, an old client.** The old client's decoder ignores fields it doesn't know (ADR 0002), and relays nothing new.
- **A new client, an old server.** Go's `encoding/json` ignores unknown fields; the call ends and the heartbeat counts as before.
- **An old client, a new server.** As ADR 0067: everything else as before.
- **A bad value.** The server reads `quality` and each system's counts on their own. A quality out of range (a negative count, more than a day of audio, a tuning error over 100 kHz) is dropped and counted in `radioarchive_recorder_protocol_events_total{kind="bad_call_quality"}`, and the call ends as usual. Bad counts are dropped and counted as `bad_heartbeats`, and the system's decode rate and the rest of the heartbeat are taken. Neither closes the socket. A reason the server doesn't know is left out, so a later plugin can add one.
- **Versions.** Nothing changes the protocol version. (The rule that refused a client more than one minor version behind (R6) was dropped on 2026-12-11, after it stopped recording in production for about 11 hours: a client is now refused only for its protocol, ADR 0002.) Each part works with any other; the numbers appear once the plugin, the client and the server are all releases with this ADR.

## Why these choices

| Considered | Chosen instead because |
|---|---|
| Signal and noise histograms anyway | The release fills them with 999 for every trunked call; exporting a constant would look like a measurement |
| The quality on the recording's upload, which is queued and retried | Duplicate uploads and refused calls would need their own rules, and the upload can arrive hours late. The live `call_end` is sent once, as the call ends, for refused calls too; a call_end lost with the connection is a gap in a metric, not in the archive |
| Labelling by talkgroup | Thousands of series per recorder, and it says which talkgroups a site hears badly. Per system is enough to see a recorder's reception change |
| A ratio per call only | A histogram of errors a second shows how many calls were bad, and a counter pair (errors, audio seconds) gives the overall rate over any window; both are cheap |
| Counting missed calls in the client or the server | Only the plugin sees a call the recorder didn't record: nothing of it leaves the recorder |
| A message per missed call | A missed call can't be withdrawn or listened to; it's a count. Totals in the heartbeat survive lost datagrams, and the heartbeat already runs every 3 s per system |
| Counting a call missed when another call records its talkgroup | A failed superseding grant on another site (multi-site systems) is then not really missed, but the same state also marks a talkgroup that moved channel with no recorder free, which is. Counting both is the honest default; the superseding case needs a preferred-site setup and is rare |
| Missed calls from `call_start` alone | The recorder also calls it for repeated grants of a call already held, and not again when a call turns encrypted on a later update. `calls_active` lists every call after every new grant; `call_start` catches what changes in between |

## The dashboard

`deploy/monitoring/dashboards.d/RadioArchive/recorders.json` gains, per recorder and system:

- **Decode errors a second of audio**: `rate(errors[15m]) / rate(audio[15m])`, and spikes the same way.
- **Calls decoded without an error**: the 0 bucket of the error-rate histogram over its count, in 1 hour windows.
- **Tuning error**: the median, with the 10th and 90th percentiles, all from the buckets. (A mean from `sum / count` was shown at first. A negative error makes the running sum go down, and `increase()` reads every fall as a counter reset, so the mean climbed with the running sum to about 100 kHz over two days and dropped to 0 when the server restarted. It was removed on 2026-12-04.)
- **Calls missed and encrypted**: increases in each 5 minutes, missed by reason.

## Consequences

- R126 is new; R90's list of metrics gains each recorder's call quality.
- The plugin is 0.3.0. The recorder host needs the new plugin (the recorder image or the `.so`) and the new client; nothing in their configuration changes. The server needs a release for the metrics, and the dashboard file copied again (`docs/deploy.md`).
- Until a recorder runs both, the dashboard shows nothing for it on these panels.
