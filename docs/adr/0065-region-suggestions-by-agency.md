---
status: accepted (2026-11-30, by the implementer; the owner approved the idea, and the rule is delegated)
---

# 65. Region suggestions by agency: a region's family learns its groups

Date: 2026-11-30

Amends [ADR 0061](0061-call-artwork.md)'s **Suggesting regions** (R122).

A deployment's regions can be several agencies' maps side by side ("ABC District 1".."ABC District 27", "XYZ Central", "XYZ Northern"...), and its talkgroups belong to more agencies than have maps. Matching on numbers alone suggested "ABC District 22" for another agency's "ICC CMD 22 - Seaport" (its 22 is a channel number), and "ABC District 2" for a rescue service's "Rock Point 02 (INCIDENT)". Suggestions are worked out on every read and nothing stores a skip, so a wrong one came back for good. The server has no link between a region and an agency, and group names don't match region names ("XYZ ..." regions, group "Metro Fire Service"), so the suggester learns the link from the regions the admin has already set.

| Part | Choice |
|---|---|
| **A region's family** | The first word of its name, up to the first space, without the punctuation at its ends, in lower case (`artwork.Family`): "ABC District 8" and "abc district 9" are `abc`, "XYZ: Central" is `xyz`. A region of one word ("North") is a family of its own; "District 8" is family `district` |
| **A family's groups** | The groups of every talkgroup whose region is one of the family's. A talkgroup in no group gives its family "no group" |
| **Which regions are suggested** | A family's regions only for talkgroups in at least one of its groups (a talkgroup in no group: only for families that have "no group"). A family no talkgroup is in yet is suggested for any talkgroup, as before |
| **Matching** | Unchanged (words, then the one number; a tie is no suggestion), but among the regions the talkgroup may have: two "5"s in different families are no longer a tie for a talkgroup that may only have one |
| **The handler** | `GET /api/v1/admin/regions/suggestions` hands `Suggest` every talkgroup with its groups and region; those that name one teach, the rest are suggested for |
| **The page** | The Suggested regions hint says so in one sentence |
| **Tests** | `TestFamily`, `TestSuggestByFamily` (internal/artwork); `TestIntegrationRegionSuggestionsByFamily` (two families, an agency with no maps, a rescue service, a talkgroup that still gets "ABC District 5") |

## Why "every family until its first is set"

A new deployment, or one that has just uploaded a second agency's maps, has no region set yet. Suggesting nothing then would hide the one help R122 gives for the first talkgroups. Suggesting everything means the wrong guesses of before show up until the admin sets one region of that family; setting one (by a suggestion's button or by hand) is the step that teaches it, and from then on another agency's talkgroups no longer see that family. The other way, "none until set", would be quieter on a mixed deployment but give a new one nothing.

## Why not a stored skip

With the families, a wrong suggestion comes from a family that has learned a group it shouldn't have, and the fix is where the region was set, not a list of refusals to keep up. A skip store would also need its own page, export and clearing on upload. Not added; it can be if wrong suggestions inside one agency turn out common.

## Consequences

- A talkgroup in a shared group (say "Fireground", alongside its agency's group) teaches its family that group too, so another agency's talkgroups in "Fireground" may still be offered that family. Putting a region on talkgroups only through their agency's group keeps it clean.
- Region sets without an agency word ("North", "North East", "South") fall into families by their first word: once "North" is set, "North East" follows its groups, while "South" is still suggested for any.
- The word matching is as before: a family word in no more than half the regions' names ("xyz" when there are more "ABC" regions) is one of its regions' distinctive words, so a talkgroup must say it ("XYZ Northern Ops") to get one of them by words.
