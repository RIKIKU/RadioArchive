---
status: proposed
---

# 60. Naming a patched call by the listening set

Date: 2026-11-29

The owner, 2026-11-29: a listener had only VF13 - Dispatch (TG 30513) in their set. A dispatcher had patched 513 with VF08 - Dispatch (TG 30508). The now-playing display named the call "VF08 - Dispatch", even when the speaker was definitely on 513.

That's how the call arrives. On Motorola P25 a patch's traffic is granted on the supergroup ([ADR 0002](0002-recorder-protocol.md), "Patches" and "Motorola patch grants are on the supergroup"), so trunk-recorder records the call once, under the supergroup, with the patch's other talkgroups in `patched_talkgroups`. R16 stores it that way, and every view named the call by the talkgroup it was recorded on. Which talkgroup the speaker keyed up on can't be known: the grant, the audio and the call all carry only the supergroup.

The owner chose to name a patched call by the talkgroup in the listener's set that made it play, and to say what it's patched with under the name. The rest of this ADR, which views and how, is the implementer's (spec "How to use this spec", item 6).

## The owner's decisions

| Part | Decision |
|---|---|
| **The name** | The talkgroup in the listener's listening set that made the call play: "VF13 - Dispatch" in the report |
| **Under it** | "Patched with VF08 - Dispatch", naming the patch's other public talkgroups |
| **Several of the patch in the set** | The recorded talkgroup if it's one of them, else the first by the set's order; the rest are listed under it |
| **None of the patch in the set** | Playing a recording from a link, say: the recorded talkgroup, with "Patched with …" |
| **Hidden talkgroups** | Never named. The gate already keeps any call with a hidden or ignored talkgroup in its patch from every public surface (R16, R32), and that stays |
| **The call page from a share link** | No set to go by: the recorded name, with "Patched with …" |
| **Admin pages** | Unchanged |

## Which views

A view names a patched call by the talkgroups it **follows**, in their order: the talkgroups that put the call in front of the listener.

| View | Follows | So a patched call is named |
|---|---|---|
| **Now-playing display** (ADR 0051): the name, TG number, LED mark, agency and priority mark, and the live region's words | The listening set | By the set. "Patched with …" is a line of its own under the name, always there and empty for a call with no patch, so the display's height never changes (R113) |
| **The calls heard under it**, and the slim line on other pages | The listening set | By the set, the name alone: there's no room for a second line, and the line is one row by design |
| **The dock**: Avoid's, Share's, Add to basket's and More actions' labels | The listening set | By the set. **Avoid** turns off that talkgroup, the one shown, since it's the one in the set; before, it turned off the recorded talkgroup, which for a call heard only through a patch wasn't in the set, so Avoid skipped the call and changed nothing |
| **Recent calls' rows**, Play from here, and the dock's replay of one | The listening set by default; with talkgroups chosen in the filter, those; with every talkgroup, none | By what the list follows, with "Patched with …" under the name. Listen live on an in-progress row adds the talkgroup the row names, which is already in the set when it's the set's |
| **A call's page** (from a share link) | Its card follows none; the list under it follows the card's talkgroup | The card by the recorded talkgroup, with "Patched with …"; the list by the card's talkgroup |
| **A shared conversation's cards** | None | By the recorded talkgroup, with "Patched with …" |
| **The basket** | None | Unchanged: by the recorded talkgroup. It's a list of calls kept, not a view of the set |
| **The queue** | | The web has no list of queued calls, only a count, so there's nothing to name. Its rules (R43) already treat a patched call as heard on every talkgroup of its patch |
| **Live notices** | | The web's notices (the recorder notice, a fireground link's) name no call, so nothing changes |

## How

| Part | Choice |
|---|---|
| **Where it's worked out** | In the browser, from what it already has: the call's talkgroup and `patched_talkgroups`, the listening set, and the catalogue (`web/src/lib/call/patch.ts`). The server and the wire are unchanged, so the Android app, which gets the same change separately, isn't affected |
| **Names of the other talkgroups** | The catalogue's. Only public talkgroups are in it, so a hidden one could never be named even if one reached the browser; a patched ID the system doesn't list isn't in it either, and is left out rather than shown as a bare number |
| **The catalogue on every page** | The now-playing display and the dock are on every page, the admin pages too, which don't read the catalogue. Pages that read it (Listen, Recent calls, a call, a conversation) share what they read; elsewhere it's read once, the first time a patched call needs it (`catalogue.svelte.ts`). Until it's in, a patched call has its recorded name, as before |
| **Systems** | With several systems (R15), only the call's own system's talkgroups match the set, as the live feed's do (ADR 0007) |
| **Order in "Patched with"** | The recorded talkgroup first, then the others as the call lists them. "Patched with A", "A and B", "A, B and C" |

## Considered

- **Naming it by the recorded talkgroup, as before.** Correct to the recording, but the listener chose VF13 and heard a call that, as far as anyone can tell, may well have been on VF13. Naming the supergroup they never chose reads as the radio playing the wrong channel.
- **"VF08 - Dispatch / VF13 - Dispatch", every talkgroup as the name.** The name is large and cut with an ellipsis on a phone; two or three names there lose the one the listener knows.
- **Working it out on the server, with names in the call events.** The server doesn't know a listener's set order for Recent calls, and it would change the wire for the Android app, which is being changed on its own. The browser has everything it needs.
- **Guessing the speaker's talkgroup from the unit.** A unit's home talkgroup isn't known, and a dispatcher patches to talk to both.

It amends ADR 0051 (the display gains the line under the name) and ADR 0055 (what Avoid turns off), each noted at its top.

## Consequences

- R16 says how listeners see a patched call named; R113 has the line under the name; A51 checks it (`web/tests/patched.spec.ts`, with the rules on their own in `patch-rules.spec.ts`).
- The now-playing display is one short line taller than before, for every call, so nothing moves when a patched call comes on.
- Two listeners can see the same call under different names. A shared call link always shows the recorded name, so what's shared reads the same to everyone.
- The Android app is to make the same change on its own.
