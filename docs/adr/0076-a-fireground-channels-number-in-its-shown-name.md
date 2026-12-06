---
status: accepted (2026-12-07; the owner's rule on #245, the rest by the implementer)
---

# 76. A fireground channel's number in its shown name

Date: 2026-12-07

A deployment's fireground talkgroups can all be named just "Fireground", their channel number only in the label ("CH 540") and in the fireground channel number (R100). Every place that shows a talkgroup's name (R24: the web, the phone app, the car) then shows the same word for each of them. The owner asked for the number in the name, as `FGD 540`, without renaming them ([#245](https://github.com/RIKIKU/RadioArchive/issues/245)). This is R130.

## Summary

| Part | Choice |
|---|---|
| **The rule** | When a talkgroup has a fireground channel number and its name (R24's: the name, else the label, else the ID) doesn't hold that number as a number of its own, the number is added: a name of exactly "Fireground" (any case, spaces round it ignored) becomes `FGD <n>`; any other gets ` <n>` after it. "Fireground 540" and "FG540" hold 540; "Fireground 5400" doesn't |
| **One place** | `gate.ShownName` (`internal/gate/names.go`). The catalogue makes each talkgroup's name with it when it's built, and every public surface takes the name from the catalogue: its answer, search, the fireground lookups, the live feed's events, recent calls, and the call details, which now take the talkgroup's names from the catalogue as recent calls already did. A call link's preview and a zip's index and playlist are built from the call details, so they follow |
| **Stored name unchanged** | The rule is how the name is shown, never written. An import with update (R50) that sets the name back to "Fireground" from the file changes nothing listeners see; an admin who names a talkgroup with its number keeps their own name |
| **Search** | Each talkgroup with a number is also found by `fireground <n>`: "Fireground" finds them by a word, the number by a word, "Fireground 540" exactly; the shown name ("FGD 540", "fgd") finds it as any name does. A quiet talkgroup is kept for an exact `fireground <n>`, as for its exact name. The browser's own search (`set.ts`) has the same key, so the two agree |
| **Admin** | The admin API's talkgroup gains `shown_name`, given only when the rule makes it differ from the stored name. It isn't audited, as it follows from the name, label and number. The Talkgroups table shows it under the stored name ("Shown as FGD 540"), and the table's search matches it too |
| **Artwork** | The initials tile (ADR 0061) is drawn from the shown name, like everything else: "FGD 540" is "F5", where "Fireground" was "FI". A talkgroup with a region or a group picture is unchanged |

## Why

- **`FGD` and not "Fireground 540".** The owner's choice: one name everywhere, short enough for the car's rows and the LED line.
- **On the shown name, not a rename.** A rename is undone by the next import with update, since the file names them "Fireground". A rule applied when the catalogue is built survives that and needs no migration.
- **In the catalogue, not in each surface.** Every public surface already takes a talkgroup's names from the catalogue, or can (the call details took them from the call's row, joined from the same talkgroup). Making the name once there means one function, and nothing listeners see can disagree with it. It costs nothing per request: the catalogue is built once per generation.
- **"Holds the number" by digits, not as a substring.** "Fireground 5400" doesn't name channel 540, so it still gets the number; "FG540" does. Leading zeros in a name ("Fireground 0540") aren't read as the number; no name seen has them.
- **A search key, not the stored name.** The catalogue doesn't keep the stored name, and the browser never gets it. `fireground <n>` finds every talkgroup with a number by "Fireground", whatever it's named or shown as, in both searches alike.

## Considered

| Considered | Chosen instead because |
|---|---|
| Renaming the talkgroups in the database | An import with update puts "Fireground" back |
| "Fireground 540" as the shown name | Too long for the car's rows and the LED; the owner chose `FGD` |
| Applying the rule in each surface, or in the browser | Several copies of one rule, and the phone app and the car would each need it |
| The stored name sent to listeners for search | A second name in every answer, for search alone; the key does the same |
| Leaving the rule off the admin table | An admin couldn't see what listeners see; the shown name beside it is cheap |

## Consequences

- R130 is new and R24 names the shown name; A62 checks it (`internal/server/fireground_names_test.go`, `internal/gate/names_test.go`, and `web/tests/fireground-names-rules.spec.ts` for the browser's searches).
- GLOSSARY.md has **Shown name**.
- The phone app and the car need no change: they show the catalogue's and the live feed's names.
