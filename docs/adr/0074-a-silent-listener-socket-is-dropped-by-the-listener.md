---
status: accepted (2026-12-06, by the implementer: the owner delegated protocol choices)
---

# 74. A silent listener socket is dropped by the listener

Date: 2026-12-06

A listener's live socket (ADR 0007) can die without a close: a network change behind a locked phone, or a proxy dropping it silently. The browser's feed reconnects after any close (ADR 0071), but with no close it noticed only when the browser's own TCP gave up, which can take minutes. Until then the listener heard nothing and nothing said why. The Android app had the same symptom on 2026-12-05 ([#241](https://github.com/RIKIKU/RadioArchive/issues/241)).

The server already pinged every listener every 30 s, but with WebSocket protocol pings. A browser answers those itself and never shows them to the page, so the feed couldn't time the server's silence by them.

## Decision

| Part | Choice |
|---|---|
| **A ping message** | Every `LIVE_PING` (default 30 s, `public.DefaultLivePing`) the server sends each listener `{"type": "ping"}`, a text message, whether or not it has sent anything else, from the welcome on, with or without a set. The protocol ping stays beside it at the same interval: it keeps idle sockets open through proxies and finds a listener whose pong never comes |
| **The welcome says how often** | The welcome gains `ping_ms`: `{"type": "welcome", "protocol": 1, "last_event_id": N, "ping_ms": 30000}`. The protocol number stays 1: a client that doesn't know the field or the type ignores them (ADR 0007) |
| **The silence** | The browser's feed (`web/src/lib/live/feed.ts`) closes a socket that has heard nothing at all (event, frame, ping or notice) for `SILENCE_FACTOR` (1.5) × `ping_ms`, about 45 s, and reconnects as after a drop: backoff, resuming from the last event ID (R37), sending the listening set again. Until the welcome comes, it times by the default 30 s, so a socket whose handshake hangs is dropped too. The silence is timed by the wall clock, which runs on while a phone sleeps |
| **Online and visible** | When the browser reports `online`, or the page becomes visible, a socket silent past its time is dropped at once, without waiting for the timer, which may not have run while the page was frozen. A retry waiting out its backoff goes at once too; one waiting as a refusal over a limit said (ADR 0039) still waits |
| **Shown** | A dropped socket says the feed isn't connected at once, so the dock shows **Connecting** rather than looking live and silent. Nothing waits for the dropped socket's close, which may never come |
| **A throwing constructor** | A `new WebSocket()` that throws is a failed try: the feed retries after the backoff, as for a socket that fails to open |
| **`LIVE_PING`** | A Go duration of at least 1 s. Deployments leave it alone; the browser tests set 4 s, so their silence is 6 s |

## Why

- **An application message, not the protocol's ping.** The browser hides protocol pings and pongs from the page, so a message is the only thing it can time. The protocol ping stays because it does a different job: the server finds a listener gone silent.
- **Always sent, not only on a quiet socket.** One small message every 30 s per listener costs nothing next to a call's 50 frames a second, and a fixed beat keeps the client's rule simple: anything at all within 1.5 pings.
- **1.5 pings.** One late or lost ping never drops a healthy socket, and a dead one is found within about 45 s, against minutes for TCP.
- **The interval in the welcome.** The timeout derives from one constant, the server's, so a deployment or test that changes it changes the clients' timeout with it, and a client never guesses.
- **Dropping it ourselves, at once.** A socket that has stopped delivering may never deliver its close. Waiting for one would leave the dock saying live.
- **Checking on online and visible.** A frozen page's timers don't run, so the reconnect would wait for the timer after thawing. Both events mean "look now", and are cheap when nothing is wrong: a socket that heard within its time is left alone.

## Considered

- **Timing only call events and frames.** A quiet talkgroup can go hours without a call; it would need a long timeout, or drop healthy sockets.
- **A fixed 45 s in the client.** Two constants to keep in step, and the browser tests would wait 45 s for each silence.
- **Reconnecting on every `online` event, silent or not.** It would cut a live call's frames on a socket that was fine; frames are never replayed (R37).
- **A ping the client must answer.** The server needs no answer from a browser; the protocol's pong already tells it the listener is there.

## Consequences

- R37 says a silent socket is found and dropped. ADR 0071's "Does the live feed come back by itself?" loses its first two limits.
- The Android app ignores the new type and field until it uses them; it can time its own silence the same way.
- `feed-stall.spec.ts` checks a silent stall, coming back online, becoming visible, a healthy quiet feed and a throwing constructor; `TestIntegrationLivePings` checks the welcome's `ping_ms` and the pings.

This amends [ADR 0007](0007-the-live-feed-to-listeners.md) (the server's messages and the welcome) and [ADR 0071](0071-the-home-screen-app-and-the-audio-element.md) (whether the live feed comes back by itself).
