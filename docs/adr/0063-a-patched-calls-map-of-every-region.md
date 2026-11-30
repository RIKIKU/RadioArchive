---
status: proposed
---

# 63. A patched call's map of every region in its patch

Date: 2026-11-30

The owner, 2026-11-30: dispatch calls patched across districts (one district's dispatch talkgroup patched with another's, or three) showed only one district's map, which was confusing. ADR 0061 gave a patched call the picture of the talkgroup it's named by ([ADR 0060](0060-naming-a-patched-call-by-the-listening-set.md)), and that's one region.

The owner chose **one map, zoomed out to fit every district in the patch, all of them shaded, with their boundaries visible**, for two, three or more. It's the call's: each call carries its own `patched_talkgroups`, so once the dispatcher unpatches, the next call shows its own talkgroup's map again, and earlier calls keep the map of the patch they were made with. The rest of this ADR is the implementer's.

It amends [ADR 0061](0061-call-artwork.md) ("Which picture a call gets", "The API"), as noted at its top.

## Which picture a call gets

| Part | Choice |
|---|---|
| **The regions** | Those named by the call's talkgroup and its patched talkgroups that are **in the catalogue**: public, of the call's system. A hidden or ignored talkgroup's region never counts, and a call whose patch has one isn't public anyway (R16, R32). A patched ID the system doesn't list counts for nothing |
| **Two or more different regions** | The call's own picture: the **patch map** of them all |
| **One, or none** | Unchanged: the talkgroup's picture, as ADR 0061 chooses it. Talkgroups with no region (a logo, their own picture) don't stop a map of those that have one; a talkgroup with its own picture and a region counts its region, as the map is of places |
| **More than 10** | Unchanged. The key holds at most 10 regions (below); a patch of more districts than that hasn't been seen |
| **Words and credit** | "Map of District 3 and District 8", "Map of District 2, District 5 and District 9": the names sorted, as the key is. The credit is the regions' (R121) |
| **Worked out** | Each time a call is served, from the catalogue as it is, like the call's names. A region given to or taken from a talkgroup since changes an old call's picture with it, as it changes a talkgroup's |

## Drawing

As a region's map (ADR 0061), with the box around every region of the patch in place of the region's box: the frame is centred on it, it fills about 45 %, widened a fifth at a time until it shows some of the land's outer edge or half of a neighbour. Every region of the patch is filled in the accent and outlined in `--fg`, so the borders between them show; the outline is strong (3.5 units, against 1.5 for one region), since on the dark map two adjacent districts read as one shape otherwise (owner, 2026-11-30). A patch map's key carries its own drawing version, `PatchRendererVersion` (now "2"), so a change to how patches are drawn is new URLs while region maps keep theirs; the neighbours of any of them (not in the patch) are outlined firmer, as a region's are. Drawn by the same code (`Map.DrawAll`; `Map.Draw` is it for one region, byte for byte as before, so `RendererVersion` stays "1"), when first asked for, light and dark, among the renderer's last 96 kept.

## The key

The same route and shape as every picture's: `GET /api/v1/artwork/{key}`, 32 lower-case hex digits, `private, max-age=31536000, immutable`. The Android app fetches only that.

| Part | Choice |
|---|---|
| **What it holds** | One 128-bit block: a check (32 bits, "PATC"), the theme (1 bit), how many regions (4 bits), each region's place in the version's names sorted (9 bits each; at most 500 regions, ADR 0061), and zeros. **Enciphered with AES-128** under the first 16 bytes of SHA-256 of "patch", the renderer's version and the regions' version |
| **Deterministic** | The same regions, theme and version are always the same key, in any order the patch lists them |
| **Changes with the picture** | New outlines or names are a new version, so a new cipher key and new URLs; the old key no longer reads back, and answers 404 |
| **Served after a restart** | The gate reads the regions back out of the key (`artwork.PatchFromKey`), with the catalogue's names and version: no table, nothing remembered. It serves it only while **every region in it is a public talkgroup's** in the catalogue, and the key read back is the key made again; else the same `404 artwork_unavailable` as a key that never was |
| **No writes** | Serving a call writes nothing, as P4 asks of public requests |
| **The catalogue's names** | `GateRegionMap` reads every region's name with the version and credit, in one statement, so one snapshot |

The cipher isn't for secrecy: anyone with the version could read a key, and it names only regions, which the alt text names anyway. It makes a patch key look like every other, 32 hex digits, and makes a made-up key fail the check (2^-32, and the zero padding).

## The API

Each call the browser gets gains `artwork`, **only for a call whose patch has a patch map**; absent otherwise, and the call shows its talkgroup's picture from the catalogue, as before. Older clients ignore it.

```json
"artwork": {
  "url": "/api/v1/artwork/0f3c2a9be1d74e5a8c6b11d2e4f7a903",
  "dark_url": "/api/v1/artwork/7a1e09c4d2b85f36e0a4c91b7d3e2f58",
  "alt": "Map of District 3 and District 8",
  "credit": "Map data © State of Example, CC BY 4.0"
}
```

The same shape as the catalogue's talkgroup `artwork` (ADR 0061): `url` in the light theme, `dark_url` in the dark (always different for a patch map), `alt` the regions in words, `credit` the regions' credit or null.

| Where | |
|---|---|
| **The live feed** | `call_start`, `transmission`, `call_end` and `call_delayed` events, beside `patched_talkgroups`, worked out again whenever the gate checks the call again (a transmission can grow its patch) |
| **The call details** | `QUERY /api/v1/calls` (a call's page from a share link, a conversation, the basket) and Recent calls' `/api/v1/recent-calls`: each call's `artwork` |

**For the Android app:** when a call has `artwork`, set the media session's artwork from it, the theme's URL, exactly as from the catalogue's talkgroup; else the talkgroup's, as now. On a live call, take `artwork` from each event that has `patched_talkgroups` (absent there means none: back to the talkgroup's).

## The web

The now-playing display's square (R113) shows the call's `artwork` when it has one, else the talkgroup's from the catalogue, with its credit and words. A call replayed from Recent calls, a call's page or a conversation carries it from the call details. The web sets no Media Session metadata and its call cards show no picture, so nothing else changes.

## Considered

- **Each talkgroup's map side by side, or the first region's only.** The owner chose one map of them all.
- **Remembering each patch map's key in a table when it's first needed.** Served after a restart too, but a public request would write a row, against P4, and the table grows with every version.
- **Finding the patch from the calls on a miss** (the distinct patches of public calls). A scan of the calls, or an index for it, on every unknown key.
- **A SHA-256 key, as a region map's.** It can't be read back without a record of what it was made from.
- **Only serving patches a call has.** Anyone can ask for a map of any public regions together, which draws one more picture of public data; the requests limit (R73) bounds it, and the renderer draws one at a time.

## Consequences

- R119 says a patched call's picture; R120 that a call carries it; A57 checks it (`internal/server/patch_artwork_test.go`, `internal/gate/patch_test.go`, `internal/artwork/patch_test.go`, and `web/tests/artwork.spec.ts`).
- The Android app is to use the call's `artwork` on its own, afterwards.
