---
status: proposed
---

# 81. A listening set as one stream for speakers

> **Amended by [ADR 0082](0082-features-being-tried-out-and-the-speakers-links.md) (2026-12-31).** Play on a speaker is a feature being tried out. While it isn't for everyone, the stream opens only for a link carrying a token the server gave someone it's open to, checked once as it opens; anything else is answered as a route that doesn't exist. The text below is as it was decided.

Date: 2026-12-16

[Issue #267](https://github.com/RIKIKU/RadioArchive/issues/267), stage 1: network speakers people already own play a listening set. The owner decided that calls play back to back with silence between them and no announcements, that the stream carries the listening set of whoever starts it, that it's a public listener, and that the targets are Google Cast's default media receiver, AirPlay from Safari's own controls, and DLNA players opening a plain URL. The speaker fetches the URL by itself, with no cookie or header. The rest is decided here. `SPEC.md` R138-R142, A70-A74.

This ADR amends [ADR 0001](0001-technology-stack.md) ("the server never transcodes") and R75 ("the server sends no continuous stream"): both still hold for everything but this.

## Summary

| Part | Choice |
|---|---|
| **URL** | `GET /api/v1/stream.mp3?set=1001,1002p,1010-1015`: the set as a share link has it (ADR 0008), whole or refused with `400 invalid_set` by its form alone |
| **Sound** | MP3 (MPEG-1 Layer III), 48 kHz, mono, 64 kbit/s constant |
| **Transport** | One HTTP response that never ends. No HLS |
| **Headers** | `audio/mpeg`, `no-store`, `Accept-Ranges: none` (a `Range` is answered `200` with the sound from now), `X-Accel-Buffering: no` |
| **Source** | Live audio, through the same gate subscription as a browser's socket. A delayed talkgroup's call, which has no live audio, plays from its recording |
| **Overlap** | One call at a time, in the order they start; a priority talkgroup's goes ahead of those waiting; 480 ms of silence between calls |
| **Behind live** | A call that has ended and whose turn comes over 1 minute after it started is skipped; one still going is joined where it is |
| **Added delay** | 2 s of silence at the start, 0.4 s in hand for each call, then the speaker's own buffer |
| **Encoder** | Our own, `internal/mp3`, in Go, for this one job. Opus is decoded by `github.com/pion/opus` (MIT, Go) |
| **Sharing** | A live call is decoded and encoded once; every stream that plays it copies the frames |
| **Limits** | `LIMIT_STREAMS_PER_CLIENT` 4 and `LIMIT_STREAMS_TOTAL` 16, by the live sockets' rules (ADR 0037), counted apart |
| **Website** | One button, Play on a speaker. Cast through the browser's own Remote Playback API: no third-party script |

## Codec and transport: what the players say

Read on 2026-12-15. No Cast, AirPlay or DLNA device was available, so all of this is documentation, not a trial.

- **Google Cast.** [Supported media](https://developers.google.com/cast/docs/media) lists MP3, AAC, Opus, Vorbis, FLAC and WAV for audio devices, and progressive download among the delivery methods. It asks for CORS headers on adaptive streaming (HLS, DASH), not on a plain file.
- **Sonos**, as a widely owned network speaker with published formats: [Supported audio formats](https://docs.sonos.com/docs/supported-audio-formats) has MP3 over HTTP at 48 kHz among others, and no Opus.
- **DLNA.** Its MP3 media profile is, by secondary sources, MPEG-1 Layer III at 32, 44.1 or 48 kHz and 32 to 320 kbit/s; the lower rates, 16 to 24 kHz, are a separate extended profile. The guidelines themselves weren't found, so this is **not confirmed**. It's why the stream is 48 kHz, though the radio's audio stops at 4 kHz.
- **Safari and AirPlay.** Safari plays MP3. Apple's archived guidance says media servers must answer byte ranges, which a sound with no end can't. Internet radio has none either, and Icecast's answer to it is the one taken here: ignore the range and send `200`. **Not confirmed** on an Apple device.

So MP3 over one response is the one format all of them name. **Opus** would need no encoder but leaves out some speakers, and live Ogg Opus in Safari couldn't be confirmed. **AAC** is as widely played, but a Go encoder is a much larger thing to write, and the existing ones are LGPL or wrap C. **HLS** gives AirPlay nothing it lacks, adds several segments of delay (commonly 6 to 30 s), needs CORS for Cast, isn't read by many DLNA players, and turns one connection that can be counted and cut into a set of cacheable files that can't be silenced at once (R31).

At 64 kbit/s the encoder's error is about 43 dB below speech. A lower rate would save little and make players that wait for a number of bytes wait longer.

## The encoder

- Nothing in Go's standard library makes MP3. The Go encoders found are ports of an LGPL-2 encoder; `libmp3lame` is LGPL and C, which would end the static, cgo-free binary (ADR 0001).
- `internal/mp3` uses long blocks only, no psychoacoustic model and no bit reservoir, and encodes up to 8 kHz. That's enough for 4 kHz speech, and small enough to read. With no reservoir **every frame stands alone**, so calls and silence are joined, shared and cut by copying frames.
- MP3's patent licensing programme [ended in 2017](https://www.iis.fraunhofer.de/en/ff/amm/consumer-electronics/mp3.html): there's nothing to license.
- It's checked against a decoder that isn't ours, `github.com/hajimehoshi/go-mp3` (Apache-2.0), in tests only; it isn't in the binary. Chromium, Firefox and WebKit play it.
- The binary grows by 0.44 MB (18.85 to 19.29 MB, stripped). The image gains nothing else.

## Live audio, through the gate

- A stream subscribes to the live feed as a browser's socket does, signed out. Hidden and ignored talkgroups, patches (R16), delays (R23) and withdrawals (R31) are therefore the gate's, decided once for everyone; the stream's code can't read a talkgroup's state. `internal/public`'s import rule still holds.
- The set is never compared with the catalogue. A hidden, an ignored and an unknown talkgroup are the same to it: silence. There's no error, count or header that differs (A71).
- **Finished calls** instead of live audio would be simpler and have no gaps, but put every call at least its own length behind, and P2 is live first.
- **Mixing** overlapping calls would keep up, but two people talking at once can't be followed. The browser's player queues too.

## How far behind

A stream's own delay is small and fixed; it falls behind only when calls overlap, as they do for a browser. A browser's listener can see the queue and press Skip or Catch up; a speaker can't. So the stream catches up by itself: after a minute a finished call is left out. A live call that has said nothing for 5 s lets a waiting one in. One minute is a default the owner may change (`behindMax`).

## Limits and cost

Measured on an Intel i7-8700 (one core = 100 %), the whole API process, 5 calls at once:

| | CPU | Memory |
|---|---|---|
| Idle, no calls | 0.2 % | 20 MB |
| 16 streams, no calls | 1.1 % | 21 MB |
| 5 calls, no streams | 1.3 % | 21 MB |
| 5 calls, 1 stream | 3.9 % | 24 MB |
| 5 calls, 16 streams | 5.5 % | 24 MB |
| 5 calls, 50 streams (limits raised) | 7.8 % | 31 MB |

- A call costs about 0.5 % of a core to transcode, once, whoever hears it. A stream costs about 0.1 %, and under 0.3 MB.
- **Vanished or stalled.** A closed connection ends its stream at once. One that stops reading is ended 10 s after the system will hold no more for it; the stream's connection holds 32 KB, 4 s of sound, rather than the minutes the system would give it. Measured: 20 s from the speaker's last read, directly; a closed connection, under 20 ms.
- **Behind a proxy that reads on** the API can't see a speaker stall, as the proxy goes on accepting. nginx's `send_timeout` doesn't help: each piece of sound arriving resets it. The place is freed once the proxy's own receive buffer is full: 45 s with Linux's usual 6 MB limit on that buffer (`net.ipv4.tcp_rmem`), and more than 4 minutes, when the run was stopped, on a host that allows 32 MB. A speaker that closes its connection is still let go at once. Until then it holds one of its own network's 4 places, at the cost above.
- 16 streams in all is 1 Mbit/s of upload. 4 a client covers a home with several speakers, which all count as one.
- No stream has a longest life: the owner wants it never to stop.

## The proxy

The production example's `location /` already turns buffering off, and something is sent every 120 ms, so its 5-minute timeout is never met: the stream works through it unchanged. A location of its own adds `chunked_transfer_encoding off`, since some older players can't read chunks, and `access_log off`, since **the address holds the listening set**. A share link's address does too, but a speaker's would be fetched again and again. A deployment that doesn't take the new location logs it, as the privacy policy says of any address.

## The website

- **Cast.** Google's sender script would need the site's CSP (`script-src 'self'`) loosened and the privacy policy changed, so it isn't used. Chrome and Edge have the [Remote Playback API](https://developer.mozilla.org/en-US/docs/Web/API/Remote_Playback_API) built in: `audio.remote.prompt()` shows the browser's own list of speakers. By Chromium's source, Android hands the speaker the URL; on a **desktop** the tab stays the source and has to stay open. Neither was tried on a device. Anyone who wants the speaker to play by itself from a desktop has the link.
- **AirPlay.** The stream in Safari's own `<audio controls>`, which have the AirPlay button. A few seconds after a pause the stream is let go, so the next play is live.
- **Copy stream link**, everywhere. A set too long for a web server's 8 KB request line is said to be, rather than giving a link that fails.
- Starting it there stops live listening in that page, or the same calls would be heard twice, seconds apart.
- A speaker keeps the set it was started with.

## How each choice is verified

- `internal/mp3`: speech through the encoder and an independent decoder, 30 dB or better; extremes; the code tables complete.
- `internal/speaker`: one call whole and once, overlap and priority, skipping and joining, pauses, withdrawal, sharing one track, delayed calls, packets that aren't Opus, a long call's memory. Each call is a tone of its own, encoded with libopus as recorders do and read back by the independent decoder.
- `internal/server`: `TestIntegrationA70Stream` to `A73Streams`, `TestIntegrationStreamStalls` and A10's probes, over HTTP with a real database.
- `web/tests/speaker.spec.ts`: A74 in Chromium, Firefox and WebKit, with the real stream and a made-up list of speakers.
- **Not verified**: any real Cast, AirPlay or DLNA device, real Safari, and Cast's list in a real Chrome.

## Consequences

- The delay a listener hears is the speaker's buffer on top of: 2.2 s from the recorder client hearing a call's first packet, if the speaker plays from the first byte and never waits (0.3 s in the server, the rest the 2 s the stream starts with; the same through nginx). Chromium adds 2.5 s, Firefox 2.2 s and WebKit 0.8 s, so 3 to 5 s in a browser. A speaker adds its own, which couldn't be measured.
- No now-playing title reaches the speaker: ICY metadata would carry one to some, and is left for later.
- Cast devices fetch the URL themselves, so the radio's name must resolve and its certificate be trusted from the speaker. A sign-in gate in front of the site stops them (`docs/deploy.md`).
- The Android app can hand the same URL to its own Cast support.
