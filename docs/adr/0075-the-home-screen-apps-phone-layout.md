---
status: accepted (2026-12-06; the owner's scope on #239, the rest by the implementer)
---

# 75. The home-screen app's phone layout

Date: 2026-12-06

The home-screen app (R127, [ADR 0071](0071-the-home-screen-app-and-the-audio-element.md)) was the whole website with an icon. The Android app is built around one phone screen: a top bar, a Live / Recent calls tab row, a two-page swipe between them, the listening controls fixed at the foot of both, and a replay bar above them during a replay (the Android app's ADR 15). The owner asked for the home-screen app to look and behave like that on a phone, and for nothing else to change ([#239](https://github.com/RIKIKU/RadioArchive/issues/239)). This is R129.

## Summary

| Part | Choice |
|---|---|
| **When** | From the home screen (`navigator.standalone`, or `display-mode: standalone`) at a phone's width (under 48rem, ArchiveUx's phone breakpoint), on Live (`/`) or Recent calls (`/recent`). Everything else is the site as it was: every browser tab, desktop or phone, any other page in the app, and a desktop's installed app |
| **Marked before the first paint** | An inline script in `app.html` sets `data-standalone` on the root by the same rule as `platform.ts`'s `standalone()`, and adds `viewport-fit=cover` to the viewport. The layout sets `data-screens` while the two screens show. Every rule of this ADR's styles is under one of the two, so a browser tab can't match any of them |
| **Two screens** | A tab row under the top bar, **Live** and **Recent calls**, over a pager holding both pages side by side, one in view (`Screens.svelte`). The app opens on Live (the manifest's start, `/`) |
| **A swipe** | The pager scrolls sideways and snaps to a screen (CSS scroll snap): the browser's own swipe, with its momentum and its edge. When it comes to rest the screen most in view is chosen |
| **The tabs** | The ARIA tabs pattern: `tablist`, two `tab`s each controlling a `tabpanel`; the arrows, Home and End choose as they move; only the chosen tab is in the Tab order. The screen out of view is `inert`. The swipe is a second way, never the only one |
| **The address** | The chosen screen is the address, `/` or `/recent`: Recent calls is a step forward from Live (marked in the page's history state), so Back there returns to Live, as Android's Back does; Live from Recent calls goes back that step when it was one, else forward. A reload opens the screen it was on |
| **Each keeps its place** | Both pages are drawn at once and stay drawn, each scrolling on its own, so a swipe to Live and back finds Recent calls where it was. Recent calls keeps the last address it had (its filters) while Live is in view, and a tab or swipe back returns to it |
| **What's playing** | At the top of each screen, as on the site's pages: the whole now-playing display on Live, the slim line on Recent calls while listening. The page's heading is visually hidden: the tab names the screen |
| **The foot** | The dock, outside the pager, at the screen's foot on both screens, so nothing at the foot moves during a swipe. A replay's bar is the dock's own (ADR 0023), above the live controls, as on Android. No bottom bar on the two screens |
| **Basket and admin** | With no bottom bar, the top bar has a Basket link (its count on its corner) and, for an admin, an Admin link to the first admin page. Those pages are the site's, with the bottom bar back; its Listen and Recent lead back to the screens |
| **Messages** | The account's one question and the sign-in notices go above the tab row, as they're about both screens |
| **Safe areas** | `viewport-fit=cover` from the home screen only. The top bar, the page and the screens keep out of `env(safe-area-inset-*)`; the dock's surface reaches under the home indicator, its controls above it |
| **Status bar** | `apple-mobile-web-app-status-bar-style` stays `default` (an opaque bar, never over the page). A `theme-color` meta, from the home screen only, follows the page's background as drawn (ArchiveUx's `--bg`), so it changes with the theme and the look as the account menu changes them |
| **Launch images** | `apple-touch-startup-image` for ten iPhone screen sizes (every one on iOS 16 or later), light and dark: Harbour's `--bg` with the app's icon in the middle. Made at build time by `web/scripts/launch-images.mjs` (Node's zlib, no image library) into `static/launch/`, which git ignores: about 330 KB in the build, none in the repo |
| **App-like** | From the home screen: no tap highlight, `overscroll-behavior: none` on the page (each screen contains its own), and no text selection or callout on buttons, tabs and the top bar's links. A call's details and the lists stay selectable |
| **Accessibility** | As the site's: AA in both looks and themes, axe on both screens with a replay, real buttons and tabs |

## Why

- **Only from the home screen, and only at a phone's width.** The owner's condition: Safari tabs, desktops and Android browsers don't change. An installed app on a desktop (Chrome's Install) is standalone too, but a phone layout on a wide window would make it worse, so the width decides as well. An Android phone's installed copy of the site would get the screens; that's an installed app, not the browser, and the native app is the Android answer anyway (ADR 0071).
- **A CSS scroll-snap pager.** The swipe is the browser's own: it follows the finger, has momentum, respects reduced motion for the tabs' scroll, and needs no touch handling of ours. A swipe we drew ourselves would fight each screen's own vertical scroll.
- **Both pages drawn at once.** The Android app keeps both screens' state for the app's run. SvelteKit draws one page under a layout; the layout draws both instead, from their own components, so nothing is written twice and every other page is untouched. Each loads the catalogue for itself, so opening the app asks for it twice; it's cached by the browser after the first.
- **The address, not a state of its own.** Back, a reload and a link to `/recent` all work as on the site, with no second notion of where the listener is.
- **A Basket and an Admin icon, not a menu.** The owner wants no phone menus. Two icons in the top bar keep both a tap away; the account menu was already there.
- **Status bar `default`.** `black-translucent` puts white status-bar text over the page, unreadable on Harbour's light background. With `default` iOS draws its own opaque bar; the theme-color tints it to the page's background where iOS does that. Only a real iPhone shows which it does.
- **Launch images made at build time.** Twenty PNGs of up to 1320 × 2868 would be a few hundred KB in git for every colour change. The script reads the colours from ArchiveUx's tokens, so a change there changes them.

## ArchiveUx

The frame has no notion of a phone without a bottom bar: its dock and `.notice-place` sit above `--bottom-bar-height` on phones whatever the app passes. The app overrides those two placements, and the top bar's and page's safe-area padding, under `data-screens` and `data-standalone` only. ArchiveUx has no tabs component either; the tab row is built from its tokens and its ghost button. Both would belong in ArchiveUx if PagerArchive wants a home-screen layout too.

## Considered

| Considered | Chosen instead because |
|---|---|
| Keeping the bottom bar under the screens | Two ways to the same two screens, and the dock no longer at the foot; Android has none |
| The tabs as links to the two pages, with no pager | No swipe, and each page drawn afresh, losing Recent calls' place |
| A swipe drawn with touch events | Fights each screen's vertical scroll; scroll snap does it natively |
| `black-translucent` status bar, drawn under by the top bar | White status text on a light theme: fails contrast in Harbour light |
| The launch images committed | The repo stays small; a token change would leave them stale |
| A `theme-color` meta in `app.html` with media queries | Safari tabs, desktop Safari and Chrome on Android would tint their toolbars: a change outside the app |

## Consequences

- R129 is new; A61 checks it (`web/tests/standalone.spec.ts`, and `screens-rules.spec.ts` for the rules on their own).
- R81 and R84 note that the home-screen app's two screens have no bottom bar.
- A real iPhone has to confirm what Playwright can't: the swipe's feel, the safe areas around the notch and home indicator, the status bar's colour, the launch images, and that Back (an edge swipe, where iOS gives one) returns to Live.
