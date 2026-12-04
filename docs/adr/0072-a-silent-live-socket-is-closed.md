---
status: accepted
---

# 72. A silent live socket is closed

Date: 2026-12-04

A recorder client's live WebSocket (ADR 0002) once vanished without a close or a reset: the client's network went away under it. The server's read on that socket never ended, so for about 75 minutes the recorder stayed connected, its heartbeat state stayed whatever the last heartbeat said, and neither the disconnected nor the deaf signal (ADR 0010) tripped. Nothing noticed until the client reconnected and the server closed the older socket ([#236](https://github.com/RIKIKU/RadioArchive/issues/236)).

The server had no deadline on its reads and sent nothing after the welcome, so it had no way to find a dead peer except TCP, which may take many minutes or, through a proxy that keeps its own side open, never.

## Decision

| Part | Choice |
|---|---|
| **Heartbeat window** | 30 s (`DefaultHeartbeatWindow`). Each message on the live socket, text or binary, must start arriving, and be read whole, within 30 s of the one before. The client sends a heartbeat every 5 s whether or not it has calls or the plugin is up (ADR 0002), so the window is six heartbeats. It's the same 30 s after which a heartbeat is too old for its systems to count as receiving (ADR 0054) |
| **A silent socket** | Closed by the server with `1008` and the reason `no heartbeat`, logged as a warning and counted in `radioarchive_recorder_protocol_events_total{kind="silent_closes"}`. The socket is gone, so the recorder is **disconnected** at once (R14), and the recorder notice and the existing "recorder disconnected" alert follow after their usual 2 minutes |
| **The client** | Nothing changes on the wire. It reconnects as after any close (ADR 0002). It now also logs a warning, once, when the plugin's heartbeat has been missing for 10 s (the point at which its heartbeat relays no systems), and a note when it comes back |

So a recorder whose client vanishes is shown disconnected about 30 s later, and the alert fires about 2.5 minutes after the last message, not never.

## Why

- **Any message, not only a heartbeat, extends the window.** The question is whether the socket is alive. A client that keeps sending frames but no heartbeats is broken in a different way, and a slow link that delays a heartbeat behind a burst of frames shouldn't cut off a working recorder.
- **A read deadline rather than ping/pong.** The client already sends a message every 5 s, so the server only has to notice when they stop. Pings would add server writes and need the client to answer them, for nothing a deadline doesn't already catch.
- **Disconnected, not deaf.** A silent socket is a lost connection. Closing it reuses the disconnected signal, its notice and its alert exactly as a clean close would, and the deaf signal keeps meaning what ADR 0010 says: the client is talking, and says the plugin or a control channel isn't.
- **30 s.** Long enough that a few lost or delayed heartbeats never close a healthy socket; short enough that it adds little to the 2-minute alert.

## Considered

- **Treating a stale last heartbeat as deaf, on the signals' clock.** It would catch the outage without closing anything, but the socket would stay open and half-open, and the server would keep a session for a client that has gone. Closing it is simpler and covers this too.
- **WebSocket ping/pong.** See above.
- **Relying on TCP keepalive.** It's at the mercy of the operating system's settings and of any proxy between the client and the server.

This amends [ADR 0002](0002-recorder-protocol.md) (the live socket's lifetime) and [ADR 0010](0010-recorder-signals-and-the-recorder-notice.md) (what counts as disconnected).
