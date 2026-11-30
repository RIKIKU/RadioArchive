---
status: proposed
---

# 61. Call artwork

Date: 2026-11-29

> **Amended by [ADR 0063](0063-a-patched-calls-map-of-every-region.md) (2026-11-30).** A patched call whose public talkgroups name two or more regions shows one map of them all, which the call carries as its own `artwork`. The rest stands.

Music apps put album art on Android Auto's media card. The owner wants the radio's card, and the web's now-playing display, to carry a picture for the call: an agency's logo, or, for a dispatch channel, a map of its district ([issue #195](https://github.com/RIKIKU/RadioArchive/issues/195)). This ADR settles the issue's "Shape". The server and the web are built here; the Android app sets the picture on its media session in its own repo, afterwards, from what's described under "The API".

## The owner's decisions (2026-11-29)

| Part | Decision |
|---|---|
| **District maps** | Zoomed out far enough to give a few points of reference: a district the owner doesn't know, seen on a map showing part of the state's border or half of the adjoining district, can be placed in the state very quickly (the owner's words are in the issue) |
| **Fireground channels** | The agency's logo is fine |
| **Where pictures come from** | The admin uploads them. The admin page takes whatever is uploaded, and explains the ideal sizes and shapes |
| **Never shipped in the code** | A logo is its owner's trademark, and the repo is public: pictures are the deployment's, uploaded to it |

## Which picture a call gets

The talkgroup's own picture; else its region's map; else the first of its groups, in their order, that has a picture (an agency's logo); else a tile of its first group's initials on that group's LED colour (with no group, the talkgroup's own name's initials on its own LED colour). Never blank. A patched call shows the picture of the talkgroup it's named by ([ADR 0060](0060-naming-a-patched-call-by-the-listening-set.md)).

## Pictures

| Part | Choice |
|---|---|
| **Kinds taken** | PNG, JPEG, WebP and SVG, told apart by their bytes, never by a name or a Content-Type. Up to 8 MB; an SVG up to 1 MB; at most 4,096 × 4,096 px (16 megapixels) decoded, 8,192 px a side, checked from the header before decoding, so a small file can't ask for a huge image within the API's 256 MB |
| **What's kept** | Decoded and drawn again, centred on a clear square of the longer side, at least 64 and at most 1,024 px, encoded as a PNG, or as a JPEG (quality 90) when it's an opaque square photo; smaller (768, 512, 256 px) if it would be over 2 MB. Nothing of the file but its pixels is kept: a camera's location, comments and colour profiles go |
| **SVG** | **Drawn to pixels on upload** and kept as a PNG, never stored or served as SVG. An SVG is a document that can carry scripts, links and styles that fetch; drawing it removes all of them at once, where sanitising would mean keeping an allow-list of elements and attributes right forever. And a phone's media session can't show SVG anyway. The drawing is oksvg's (below): paths, shapes, fills, strokes and gradients; it ignores text, filters, embedded images and CSS, and fetches nothing. The admin page shows the picture as drawn, so what's missing is seen |
| **Where** | In PostgreSQL, table `artwork`, by the SHA-256 of the bytes kept: the same picture is kept once, and its ID is its version. They're small, so they need no volume or object store (section 7), and the nightly backup has them with the setup (R89). A picture no talkgroup or group has any more is deleted with the change that left it |
| **Uploads at once** | One at a time per API server, so two big uploads never decode side by side |
| **Guidance on the page** | Square, at least 512 × 512 px (what Android Auto and the phone crop to and show); for a logo, a PNG or SVG with a clear background, so it sits in light and dark; anything else is taken and centred. The answer to an upload says when it was smaller than 512 px or not square |

## Regions and their maps

| Part | Choice |
|---|---|
| **The file** | A GeoJSON FeatureCollection in longitude and latitude (RFC 7946, WGS 84), up to 64 MB, read one feature at a time, so the file never sits in memory whole. Each feature with a Polygon or MultiPolygon is a region, named by a property the admin chooses (the page reads the file's properties in the browser first); left unchosen, the one that names every feature differently, preferring one ending in "name". Features of one name are one region. Coordinates that aren't longitude and latitude (a projected grid) are refused, saying to save the file in WGS 84 |
| **Kept** | Each region's outline simplified as it's read (Douglas-Peucker to 1/1,500th of the feature's size, rings smaller than that dropped, six decimal places), at most 20,000 points a region and 500 regions, in table `regions` by name; the regions' **version**, a fingerprint of every name and outline, and the **credit**, in `region_map` |
| **A new upload** | Takes the place of the regions there were. A talkgroup keeps a region of the same name; one naming a region the file leaves out names none (the foreign key's `ON DELETE SET NULL`), and the answer says how many. One audit entry, kind `regions`, records the names, version and credit before and after |
| **Drawing** | By the server, in Go: `golang.org/x/image/vector`'s anti-aliased rasterizer, no map service and no tiles. An equirectangular projection about the regions' middle latitude, true enough at a state's scale. 512 × 512 px |
| **What's drawn** | The page's colour (`--bg`) for what isn't land; every region's land (`--surface`); the land's **outer edge**, a state's border and coast, strong (`--fg`); every other border faint (`--control-border`); the region's **neighbours**' outlines firmer (`--muted`); the region filled in the **accent**, outlined. A neighbour is a region whose outline comes within 1/200th of the map's size of the region's, so two neighbours' independently simplified shared border still counts |
| **The frame** (the owner's "zoomed out far enough") | A square centred on the region, which fills about 45 % of it (a tiny region at least a fortieth of the map), widened a fifth at a time until it shows **some of the land's outer edge, or half of a neighbour** (by its bounding box), or the whole map. The outer edge is found by drawing every region on a coarse grid and keeping each land cell beside a cell of no land, so slivers between neighbours never count as coast |
| **Colours** | ArchiveUx's tokens (R80) in its default look, Harbour, light and dark, listed in `internal/artwork/palette.go`; `web/scripts/check-tokens.mjs` fails while one isn't ArchiveUx's value at the release `web/package.json` pins. One picture serves both looks |
| **The credit** (R121) | The admin gives it with the regions ("Map data © State of Example, CC BY 4.0"). It's shown wherever a map is: on the now-playing display beside the picture, in the catalogue for the app, on the admin page. It isn't drawn into the picture, where at 64 px it couldn't be read |
| **Suggesting regions** | From a talkgroup's label and name, for talkgroups with none: a region whose distinctive words (those in at most half the regions' names, so "District" isn't one) are all words of the talkgroup's ("Dispatch North" → North); else the region whose one number is the talkgroup's one number ("VF08 - Dispatch" → District 8; leading zeros don't count). Words beat numbers; a tie is no suggestion. Never set without the admin: the page has a button per talkgroup (R50: no bulk editing), and the module lists them for Set-RadioArchiveTalkgroup. Only from an agency's set of regions once some of its talkgroups name one ([ADR 0065](0065-region-suggestions-by-agency.md)) |

## The initials tile

A group's initials (a short word in capitals as it is, "EFS"; else the first letters of its first three words; else a single word's first two letters), in Go Bold (`golang.org/x/image/font/gofont`), on the group's LED colour token, with the page's own colour on it (dark on the dark theme's bright LED colours, light on the light theme's dark ones: 3:1 or better at that size), or `--accent-soft-fg` on `--accent-soft` when the group has no colour. 512 × 512 px, light and dark.

## The API

| Part | Choice |
|---|---|
| **The catalogue** (R77, R120) | Each public talkgroup gains `artwork`: `{"url", "dark_url", "alt", "credit"}`. `url` is the picture in the light theme, `dark_url` in the dark (the same URL for an uploaded picture). `alt` says what it shows in words ("Map of District 8", "North logo"), "" when the talkgroup's name beside it says it. `credit` is the map credit for a region map, else null. The fireground lookups and search give the same, since they share the catalogue's talkgroup |
| **The picture** | `GET /api/v1/artwork/{key}`: the bytes, `image/png` or `image/jpeg`, `Cache-Control: private, max-age=31536000, immutable` as recordings are (R74), `X-Content-Type-Options: nosniff`, and HEAD |
| **Versioned by content** | The key is 32 hex digits of a SHA-256 of what the picture is drawn from: an upload's bytes; a map's region, the regions' version, the theme and the renderer's version; a tile's initials, colour, theme and the renderer's version. A changed picture is a new URL, so caching for good is safe, and the key says nothing of the talkgroup |
| **Behind the gate** (P1, R32) | The gate builds the catalogue from `public_talkgroups` (migration 00031 adds the picture and region to it), chooses each talkgroup's picture there, and serves a key only while a public talkgroup in the catalogue has it. A hidden or ignored talkgroup's own picture, a key of a picture that's changed since, and a key that never was all answer the same `404 artwork_unavailable`. A10's harness probes the route (`a10_test.go`): 1001's picture is served; hidden 1003's own picture, ignored 1005's and their group's never are, nor named anywhere public. Cached copies are the listener's own browser's (`private`), as recordings' are |
| **Under the limits** | The public requests limit (R73). A phone fetches each key once: a deployment has a picture per region and per group, not per talkgroup |
| **Drawn pictures** | Drawn when first asked for and the last 96 kept in memory (about 50 KB each); the regions are read and prepared once per version |

The admin API, all audited but the previews:

| Route | What |
|---|---|
| `PUT /api/v1/admin/systems/{s}/talkgroups/{t}/artwork`, `DELETE …` | A talkgroup's own picture: the body is the file as it is. The answer is the picture kept, notes, and the talkgroup |
| `PUT /api/v1/admin/groups/{g}/artwork`, `DELETE …`, `GET …` | A group's picture, and its preview |
| `PATCH …/talkgroups/{t}` `{"region": …, "artwork": …}` | A talkgroup's region (a name, or null), or a picture already kept, by ID. Admin talkgroups and groups show `region` and `artwork` (its own picture's ID) |
| `GET …/talkgroups/{t}/picture`, `GET …/picture/{light,dark}` | Which picture any talkgroup gets, hidden ones too, and why, with its previews, uncached |
| `GET`, `PUT`, `PATCH {"credit"}`, `DELETE /api/v1/admin/regions` | The regions and how many talkgroups name each; an upload (`?name_property=`); the credit; removing them all |
| `GET /api/v1/admin/regions/{name}/map/{light,dark}` | A region's map |
| `GET /api/v1/admin/regions/suggestions` | Suggested regions |

## The web

| Part | Choice |
|---|---|
| **Now-playing display** (R113) | A small square beside the name and the two lines under it, exactly as high as they are, so the display's height never changes: empty (a quiet outlined square) when idle, the talkgroup's picture otherwise, from the catalogue, in the page's theme (the account menu's choice, else the system's). A picture that fails to load leaves the square empty, never a broken image. The map credit is small, on the right of the "Patched with" line. Not on the slim line or the calls heard: they're one line by design |
| **The Artwork page** (R84) | An admin page after Systems: the guidance; a talkgroup's picture, found by number, label or name, with **a preview of the car's card** (the dark picture full-bleed, the name and agency over a scrim at its foot, as Auto draws a music card), the reason it's that picture, its region and its own picture; the groups' pictures; the regions, their credit and their maps; suggested regions, each used by one button |

## The setup's export and import

The export gains `artwork` when the setup has any: `images` (`id`, `content_type`, `size`, `data` in base64), `regions` (`name`, and `geometry`, the outline as compact JSON text in a string, so the indented export doesn't put each number on its own line), and `credit`; and `region` and `artwork` on talkgroups, `artwork` on groups, each only when set, so a setup with none exports as it did. The import (R52) keeps the file's pictures as they are (each must be what the server keeps: `artwork.CheckKept`), takes its regions and credit when the deployment has none, or with update ([ADR 0035](0035-the-imports-update-option-and-the-modules-import-and-export.md)), and gives new talkgroups and groups their region and picture; an existing one's change only with update, as its delay's does. A row naming a region or picture in neither the deployment nor the file is refused, naming the row. The regions are one row of the results, kind `regions`, counted in the summary. The import's body limit is 32 MB, from 8, for the pictures. An export imported into an empty deployment exports the same bytes (A24, A54).

## The PowerShell module

`Set-RadioArchiveArtwork` and `Remove-RadioArchiveArtwork` (a talkgroup or a group, from the pipeline), `Get-RadioArchiveRegion`, `Import-RadioArchiveRegion` (`-NameProperty`, `-Attribution`), `Set-RadioArchiveRegion -Attribution`, `Remove-RadioArchiveRegion` (High impact), `Get-RadioArchiveRegionSuggestion`, and `Set-RadioArchiveTalkgroup -Region`. The credit is `-Attribution` in PowerShell because PSScriptAnalyzer reads any parameter named `*Cred*` as a password.

## Dependencies

| Module | Licence | For |
|---|---|---|
| `golang.org/x/image` v0.48.0 | BSD-3-Clause | Decoding WebP, resampling (Catmull-Rom), the vector rasterizer, Go Bold and its font drawing |
| `github.com/srwiley/oksvg` v0.0.0-20221011165216-be6e8873101c | BSD-3-Clause | Drawing SVG uploads |
| `github.com/srwiley/rasterx` v0.0.0-20220730225603-2ab79fcdd4ef | BSD-3-Clause | oksvg's rasterizer |
| `golang.org/x/net` (indirect, v0.62.0) | BSD-3-Clause | oksvg's charset reader |

All pure Go, so the server stays static and cgo-free (A38). oksvg and rasterx are pinned to their long-standing 2022 commits; the newest oksvg commit was a day old when this was written, and isn't taken.

## Considered

- **Sanitising SVG and serving it.** Keeps vectors crisp in the browser, but needs an allow-list kept right against every SVG trick, and the phone can't show SVG, so a raster would be needed anyway.
- **A map tile service, or a static map API.** A paid or rate-limited service, a key, and a third party seeing which talkgroups are listened to; and the owner wanted the app's own colours.
- **Drawing the maps in the browser.** The phone needs a picture for its media session, so the server draws it once for both.
- **Storing pictures on the recordings volume.** The volume isn't backed up (R89); the database is, and the pictures are small.
- **One URL with a `?theme=` parameter.** Two URLs say plainly which is which, and each is a key of its own the gate checks.
- **Drawing the credit into the map.** Unreadable at the sizes shown; given as text instead.
- **Setting regions from suggestions in bulk.** R50 has no bulk editing in the browser; a wrong guess applied to a hundred talkgroups is worse than a hundred clicks.
