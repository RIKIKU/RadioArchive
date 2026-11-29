---
status: proposed
---

# 62. LED colours as any hex colour, adjusted per look and theme

Date: 2026-11-29

ADR 0006 limited a talkgroup's, tag's, group's or system's LED colour to the 8 names of ArchiveUx's LED tokens, or none. The owner asked for any hex colour, as PagerArchive's templates take ([issue #196](https://github.com/RIKIKU/RadioArchive/issues/196)). An arbitrary colour can't be measured in advance the way ArchiveUx measures its tokens, so a dark navy would vanish on a dark page and a pale yellow on a light one. This ADR settles how the colour stays visible, and who works it out. It amends ADR 0006's "LED colours" row; SPEC.md R22 says what's wanted.

## The owner's decisions (2026-11-29)

- An admin can enter any `#rrggbb`, with a swatch. The 8 named colours stay as one-tap presets, and existing values keep working.
- The hue is kept. Where the colour falls under 3:1 against the surface it's drawn on, its lightness is moved, only as far as needed and separately for each look and theme, to reach 3:1 ("WCAG AA it is").
- The admin page previews all four and says plainly when, and where, a colour was adjusted.
- One shared function with tests does the adjusting. The API, the export and import and the module take a hex value or a preset name.

## Summary

| Part | Choice |
|---|---|
| **Stored value** | A preset's name, `none`, or `#rrggbb` in lower case. Unset is still `NULL` and is taken from the tag, groups or system (ADR 0006). Migration 00032 widens the four check constraints |
| **Accepted** | The same, in any case, with spaces round it trimmed: `#1B2A4A`, `Red`. Anything else is `400 invalid_led_colour`, in the admin API and the import alike |
| **Who works it out** | The server, in `internal/led`, once per colour. Clients draw what it sends and compute nothing |
| **What's sent** | Beside `led_colour`, `led`: `{"harbour": {"light", "dark"}, "console": {"light", "dark"}}`, four `#rrggbb`. `null` (catalogue, live feed) or absent (admin API) for none or unset |
| **Where** | The catalogue's talkgroups, the live feed's call events' talkgroup, and the admin API's talkgroups, tags, groups and systems (their own colour) |
| **Preview** | `GET /api/v1/admin/led-colour?colour=…`: the four, each with its look, theme, colour, whether it was adjusted, its lowest contrast and the surfaces |
| **Surfaces** | `--bg`, `--surface` and `--hover`, the three ArchiveUx measures its own LED tokens on (its `contrast/pairs.json`), in each look and theme |
| **Presets** | ArchiveUx's `--led-<name>` in each look and theme, as they are (they're measured there). The web still draws them from `data-led`, ArchiveUx's own CSS |
| **ArchiveUx's values** | `internal/led/palette.go`, a table of each look's surfaces and presets, which `check:tokens` compares with ArchiveUx's `tokens.css` at the pinned release, as it does `internal/artwork/palette.go` (ADR 0061) |
| **Contrast** | WCAG 2's ratio, at least 3:1 (1.4.11, a graphical object) against each of the three surfaces |

## The server sends the four

The other way was for each client to work the four out from the hex value and ArchiveUx's surface colours. That needs the same function three times (TypeScript, PowerShell, Kotlin), agreeing to the last bit after rounding, and a copy of ArchiveUx's surfaces in the Android app, kept in step by hand or by a generator in another repo. A change to ArchiveUx's surfaces would then mean a new app release before the app's LEDs were right again.

Sent by the server:

- **One function, one set of tests.** `led.Adjust` is the only place it's done; the web, the module and the Android app agree because they all read its answer. The fixed examples (a dark navy `#1b2a4a`, a pale yellow `#fff4b0`) are pinned in its tests and repeated in the web's rules test as the values the server sends.
- **The surfaces stay in one place.** `internal/led/palette.go` is checked against ArchiveUx in CI; the Android app needs no copy. An ArchiveUx release that changes a surface changes the four the next time the server starts on it, with no migration and no app release.
- **Simplest for the Android app.** It reads `led[look][theme]` and draws it. It already knows its look and theme; it no longer needs the names mapped (`NowPlaying.kt`'s `ledColour()` can go, or stay as a fallback for an older server).
- **The cost is small.** The four are 4 short strings per talkgroup with a colour, about 120 bytes; 1,000 talkgroups with colours add about 120 KB before compression, far less after (they repeat). The catalogue works them out once per rebuild, and `led.Draw` keeps the colours it has worked out (up to 1,024), so a deployment's few colours are worked out once.

The stored value stays the colour the admin chose, not what's drawn, so the audit log, the export and the admin form say what was set, and a later change to ArchiveUx's surfaces or to the function is picked up without touching the data. The admin API's `led` isn't audited or reported by the import: it follows from `led_colour`.

## How a colour is adjusted

For each look (Harbour, Console) and theme (light, dark), with that look and theme's `--bg`, `--surface` and `--hover`:

1. A colour at least 3:1 against all three is drawn as it is.
2. Otherwise its hue and saturation (HSL) are kept and its lightness moved, darker or lighter, to the lightness nearest the original whose colour, rounded to whole sRGB values, reaches 3:1 against all three. Every sRGB channel only grows with HSL lightness, so contrast against a lighter surface only grows as the lightness falls (and against a darker one as it rises), and the nearest lightness is found by halving the range 40 times. ArchiveUx's surfaces in a theme are all light or all dark, so in practice a light theme darkens and a dark theme lightens.
3. If no lightness reaches it (surfaces of mid lightness, which ArchiveUx doesn't have), the lightness that comes closest is used.

A test runs a grid of 4,096 colours through every look and theme and checks each reaches 3:1, that an adjusted one kept its hue (within the rounding), and that one step of lightness back towards the colour given would not have reached 3:1, so it moved no further than it had to.

HSL's lightness was chosen over a perceptual space (OKLCH) because it's what colour pickers show an admin as "the same colour, lighter", and because the result only has to be right, not the same in another language: only the server computes it. Darkening a pale, fully saturated yellow in HSL keeps it fully saturated, so `#fff4b0` becomes a strong gold (`#a08900`) on a light page rather than a greyish one, which keeps it reading as yellow.

## The admin page

The LED colour field, on the Talkgroups and Systems pages' editors, is a text field taking `#rrggbb` or a preset's name, a colour picker beside it (the swatch), and one-tap buttons: Not set, None and the 8 presets, each with its mark. Under it, once a valid colour is entered, the preview from `GET /led-colour`: four tiles, each the look and theme's `--surface` with the LED drawn on it, captioned "Harbour light: As entered" or "Harbour dark: Lightened to #476dbc", and a sentence that names where it was adjusted: "Adjusted to stay visible in Harbour dark and Console dark: …". The tiles' colours come from the server's answer, not from the page's tokens, so each look and theme can be shown on one page. The form refuses a value that isn't a colour before it's sent, with the server's own check behind it.

Wherever the web draws an LED (the now-playing display, the dock's replay line, recent calls, a call card, a call link's page, the basket, and the Systems page's tables), a preset is drawn by ArchiveUx's `data-led`, and a hex colour by the one of the four for the page's look and theme, followed as the listener changes them.

The initials tile (ADR 0061) is drawn on the group's or talkgroup's LED colour as Harbour draws it, so a hex colour gets the same adjusting there, and the page's own colour on it still reads at large text's 3:1.

## Considered and not chosen

- **Clients work the four out.** Above: three implementations and a copy of the surfaces in the Android app.
- **Storing the adjusted colours.** It would fix them to today's ArchiveUx and need a migration when its surfaces changed, and the admin's own choice would be lost.
- **Refusing a colour that fails 3:1 somewhere.** Most colours fail in one theme or the other (any colour dark enough for a light page is too dark for a dark one), so an admin could choose almost nothing.
- **Measuring against `--bg` and `--surface` only** (SPEC.md R22 as it was). ArchiveUx measures its LED tokens on `--hover` too, since a list row under the pointer is where many LEDs sit; doing less for a hex colour than for a preset would leave a gap the presets don't have.

## Consequences

- The Android app (its own repo, afterwards) draws `led.<look>.<light|dark>` from the catalogue and the live feed, and needs no ArchiveUx colours of its own for LEDs.
- The PowerShell module's `-LedColour` parameters and import columns take `#rrggbb` or a preset's name, offering the presets in tab completion; the server normalises the case.
- A new ArchiveUx look must be added to `internal/led` (`Looks`, the table and the `led` object). `check:tokens` fails while `palette.go` lacks any of a known look's surfaces or LED tokens, but doesn't yet know of a look it hasn't been told about.
- The SQL checks still list the 8 preset names: adding a preset is a migration, as ADR 0006 says.
