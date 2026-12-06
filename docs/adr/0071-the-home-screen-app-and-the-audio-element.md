---
status: accepted (2026-12-03, the owner's decisions on #201; the audio path's scope by the implementer, on the measurements below)
---

# 71. The home-screen app and the audio element

Date: 2026-12-03

R40 left iOS out: there was no iPhone to test on. Since then a friend with an iPhone tested a throwaway page (`/lab/iphone`, [#201](https://github.com/RIKIKU/RadioArchive/issues/201)) in Safari and from the Home Screen, on iOS 18.6.2. What it found decides what this ADR builds:

- Web Audio played straight to the speakers, as the dock has always played, is suspended by iOS as soon as the page goes to the background, until the page is visible again.
- The same Web Audio **carried by an `<audio>` element** (the context's graph ending in a `MediaStreamAudioDestinationNode` whose stream is the element's `srcObject`) kept playing: 31 live calls in about 9 minutes with the phone locked, quiet stretches of up to 3 minutes between them, nothing interrupted.
- The lock screen showed each call's title and picture (Media Session). Its pause and play reached the page. Its next never arrived in that run.
- Pausing live suspended only the context; the element kept playing its stream, and iOS repeated the last bit it had buffered, over and over.

The owner decided the rest on 2026-12-03 (the issue's design decisions). This is R127.

## Summary

| Part | Choice |
|---|---|
| **What it is** | The same site at the same address, installable: `/manifest.webmanifest`, the Android app's icon (180 px for Apple, 192 and 512 px, and a maskable 512 px), Apple's home-screen tags in `app.html`, so on every page. Not a separate app or site |
| **No service worker** | Nothing offline, no notifications (decision 6). Notifications would get an issue of their own |
| **Audio path** | On an iPhone or iPad, the live player's and a replay's Web Audio go through an `<audio>` element (`output.ts`). Everywhere else straight to the speakers, as before. A browser that can't, or an element whose `play()` is refused, falls back to the speakers |
| **Lock screen** | Where the element carries the audio: play is Resume, pause is Pause (the element pauses too), next is Skip, no previous (null). Metadata: the call as the dock names it, its picture in the page's theme; "Listening live" with the app's icon between calls |
| **Install hint** | Safari on an iPhone or iPad, in a tab: one line, "Add RadioArchive to your Home Screen: Share → Add to Home Screen", ArchiveUx's info banner with a close button, until dismissed; the dismissal kept in localStorage |
| **Resume listening** | On an iPhone or iPad, live listening notes the time in localStorage every minute and as the page is hidden; Stop listening clears it. A note under 12 hours old makes the dock's Start listening read Resume listening |
| **Sign-in** | The sign-in form's opt-in remember me (30 days), already live. Nothing more |

## The audio path, and why only on an iPhone or iPad

The owner's decision was "in every browser that supports it", with a hard condition: nothing may change on desktop or Android browsers, and a browser that gets worse keeps the direct path. So each browser was measured with both paths (`web/tests/audio-path.spec.ts`), in CI's Playwright image on Linux, five runs each, medians:

| Browser (Playwright 1.64) | Path | Start | Sink | Loopback | Stalls (5 runs) | Element's `play()` |
|---|---|---|---|---|---|---|
| Chromium | direct | 2.1 ms | n/a (no sound server) | n/a | 0 | — |
| Chromium | routed | 11.2 ms | n/a | 21.6 ms | 5 | resolved |
| Firefox | direct | 1,537 ms | 33 ms | n/a | 0 | — |
| Firefox | routed | 9 ms (the first run 1,532 ms) | 33 ms | 0.0 ms | 5 | resolved |
| WebKit | direct | 20 ms | 95 ms (the first two runs 1.1–1.2 s) | n/a | 0 | — |
| WebKit | routed | 7,018 ms (every wait timed out) | **no sound** | n/a | 10 | **never settled** |

The context's own latencies are the same on both paths (Chromium base 11.6 ms, output 32 ms; Firefox output 47.8 ms; WebKit base 2.9 ms).

- **start**: from the press until audio can be heard: the context running and, routed, the element's `play()` resolved and the element playing.
- **loopback**: a tone burst into the element's stream, against the same burst coming back out of the element's captured stream, timed in the context's own clock. It counts the MediaStream's hop, not the speakers' sink behind the element, which no headless browser exposes; on a device the element's own output adds its sink's buffer to that.
- **sink**: how long after its scheduled time the burst reaches the sound server (PulseAudio, timed with `parec`, which CI's image lacks; Firefox and WebKit play to it, headless Chromium doesn't). It's the whole output latency, the element's own output included.
- **stalls**: the element's `waiting` and `stalled` events during 3 s of tone.

What it says, browser by browser:

- **Chromium**: routed starts about 9 ms later, adds a ~22 ms MediaStream hop before the element's own output, and the element reports a stall as it starts, every time. Worse, slightly.
- **Firefox**: routed sounds no later at the sink (33 ms both ways) and starts sooner once its first context is up; the element still stalls as it starts. A media element playing also gives Firefox's media keys and the system's media controls something to show, which Web Audio never did: different controls.
- **WebKit** (Playwright's, the engine of desktop Safari but not Safari itself): the element's `play()` never settled and nothing reached the sink. Silent.

So no browser outside iOS gets better, and two get worse; the owner's rule keeps them on the direct path. Desktop browsers keep Web Audio playing in a background tab anyway, so there's nothing to gain there. Android Chrome couldn't be measured here (Playwright has no Android); an element playing is a media session there too, a different set of controls, so it stays direct as well. The routed path is scoped to where it's needed: iOS and iPadOS, every browser there being WebKit, recognised by the user agent (an iPad asking for desktop sites says "Macintosh" but has touch points; a Mac has none).

The `radioarchive.audio-path` key in localStorage (`routed` or `direct`) overrides the choice, so the owner or a tester can try the routed path on a desktop or an Android phone, and the tests can compare both.

## How the element carries it

- `Output` is made in the press that made the context, before any await: the stream destination, the element (appended to the page, hidden from assistive technology, no controls), `srcObject`, and `play()` in the gesture. The player's graph ends in the output's gain node instead of `ctx.destination`, the alert sounds too.
- A refused `play()` (`NotAllowedError`, anything but a pause's `AbortError`) or a missing `createMediaStreamDestination` reconnects the gain node to `ctx.destination` and drops the element: the call plays as before.
- **Pause** pauses the element and suspends the context; **Resume** plays the element (inside the press, or the lock screen's play) and resumes the context. That's the fix for the repeating audio.
- A replay has its own context (ADR 0012, 0016) and so its own element, played from each press and paused once replaying is over, so it doesn't hold the audio session open between replays. Live listening paused for a replay pauses its element; it plays again when the replay ends, without a gesture. WebKit lifts its gesture rule from an element once it has played from a gesture, so this should be allowed; if it's refused, live goes straight to the speakers (the fallback). Not yet tried on an iPhone.
- Stop closes the context and removes the element.

## The lock screen

The Media Session is set only where the element carries the audio, so desktops and Android browsers are left as they were. The handlers act on the player, never on the element alone:

- **play**: Resume, when listening and paused.
- **pause**: Pause. During a replay it stops the replay and leaves live listening paused rather than resuming it (`Player.pauseAll`), since pause means silence.
- **nexttrack**: Skip, exactly as the dock's.
- **previoustrack**: null. The owner chose no previous on the lock screen; the dock keeps its Previous.

The metadata follows the call being replayed, else the call playing, named as the dock and the now-playing display name it (ADR 0060): the talkgroup's name as the title, its label and the unit as the artist, its picture (ADR 0061, 0063) at the page's theme. Between calls, "Listening live" with the app's icon; once listening stops, none.

## The install hint

- Safari only: an iPhone or iPad user agent with `Version/… Safari/`, and none of the other browsers' or apps' markers (`CriOS`, `FxiOS`, `EdgiOS`, Google's app, in-app web views). Their Share menus differ, or have no Add to Home Screen.
- Never from the home screen: `navigator.standalone`, or `display-mode: standalone`.
- At the top of each page, above the now-playing display, until dismissed. "Once" is read as "until the listener puts it away": a hint shown on one page load only would be missed by a listener who opened a call link and left. It never asks again once dismissed, never opens anything, and doesn't move.
- Storage that's off or throws only means it may show again next time.

## Resume listening

- The note is `{v: 1, at}` under `radioarchive.was-listening`, written when live listening starts, every minute while it's on, and as the page is hidden (`visibilitychange`, `pagehide`): when iOS freezes the page, the last note is when it went away.
- It's offered when the page opens with a note under **12 hours** old: an overnight close is offered in the morning; last week's isn't. A note from the future (a clock change) more than a minute ahead isn't trusted.
- Stop listening, by the listener (the dock's Stop, in the bar or Actions), removes it. A start that failed leaves it; the next one replaces it.
- It's kept and offered only on an iPhone or iPad. On a desktop a reload while listening offers Start listening, as before (the owner's condition).

## Serving it

- The manifest, the icons and the Apple touch icon are static files of the build, served by the app's file server (`web.go`): `no-cache`, the CSP of every file, and the manifest as `application/manifest+json` (Go's table doesn't know `.webmanifest`). No route of the API's is under them.
- **Behind the preview gate** (Authentik's forward auth in front of the whole site): the page links the manifest with `crossorigin="use-credentials"`, so it's fetched with the page's cookies, and Safari fetches the touch icon in the signed-in session when the listener adds the page; the lab page did exactly that behind production's gate. Nothing needs to skip the gate (`docs/deploy.md`).
- **Beside PagerArchive** (ADR 0066): each app has its own subdomain (R102), so `/manifest.webmanifest` and `/icons/` here never meet PagerArchive's paths. The app switcher's link leaves the home-screen app's scope; iOS opens it in its in-app browser, as any link to another site.

## Does the live feed come back by itself?

Yes, by the code and by test. `LiveFeed` (web/src/lib/live/feed.ts) opens a new socket after any close it didn't ask for, after 0.5 s doubling to 10 s with jitter, and resumes from the last event ID (R37); a socket that closes before it opens asks whether it was refused over a limit and waits as told, else retries the same way; the server pings every 30 s, which keeps idle sockets open through proxies. `playback.spec.ts` drops the socket once and checks the resume, and now also makes the next two tries fail to connect at all and checks that the fourth gets in and the next call plays, with no press. One limit remains:

- ~~A connection that dies silently (no close: a network change behind a locked phone) is noticed only when the browser's own TCP gives up; the feed has no timeout of its own on the server's silence.~~ Since [ADR 0074](0074-a-silent-listener-socket-is-dropped-by-the-listener.md): the server sends a ping message every 30 s, and the feed drops a socket silent for 45 s, or at once when the browser comes back online or the page to the front.
- ~~A `new WebSocket()` that throws (it does for a URL the page's CSP or the browser's blocked ports refuse, which the feed's own same-origin URL never is) ends the retries.~~ Since ADR 0074 it's a failed try, and the retries go on.
- If iOS freezes the page, nothing runs until it's thawed; the reconnect happens then. With the element carrying audio the page wasn't frozen in the tester's runs.

A real locked-phone test with the tester is still to come.

## Considered

| Considered | Chosen instead because |
|---|---|
| The routed path everywhere it works | Measured: never better outside iOS; later and stalling in Chromium, different controls in Firefox, silent in Playwright's WebKit. The owner's condition rules it out |
| Falling back when the element's `play()` hasn't settled after a few seconds (as in Playwright's WebKit) | On an iPhone in the background a `play()` may wait for the page to come back; falling back then would lose background playback for the rest of the session. iOS was seen to settle it at once from a press |
| An `audioSession.type = "playback"` with Web Audio straight to the speakers | Untested in the background on the iPhone (those runs were seconds long), and Safari-only; the element was proven over 9 minutes locked |
| The recordings in an element of their own, for replays | Works on iOS, but live calls have no file to play; one path for both keeps the dock's player the one player |
| A service worker | Offline and notifications are out of the first version; a worker would only add a cache to get wrong |
| A modal or a timed install prompt | The owner wants calm: compact, no modal, no nagging |
| Resume listening starting by itself | iOS won't start sound without a tap |
| Hiding next on the lock screen | The owner chose next as Skip |

## Consequences

- R127 is new; R40 says its results are in. A59 checks it.
- The lab page's own manifest and small icons are gone: the app's manifest is on every page, its own included. The page stays until the tester's next round.
- iOS behaviour (background playback, the lock screen's buttons, Resume listening after a real close, the hint in real Safari) can only be checked on an iPhone; the tests here are an iPhone by its user agent in Chromium, Firefox and WebKit. Their audio checks read the player's meter, before the output, so in Playwright's WebKit, where the element is silent, they show the graph works, not that it's heard.
- Chrome on Android and desktops may now offer to install the site (it has a manifest and icons). Nothing else changes there.
- Since [ADR 0075](0075-the-home-screen-apps-phone-layout.md), the home-screen app on a phone has the Android app's layout: Live and Recent calls as two screens, the dock at the foot of both. Browser tabs are unchanged.
