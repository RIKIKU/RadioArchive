---
status: proposed
---

# 59. Links add to the listening set

Date: 2026-11-29

> **Partly superseded by [ADR 0068](0068-fireground-links-mark-priority.md) (2026-12-01).** A fireground link marks its talkgroups priority too, including one already in the set, and its notice says so ("Added to your listening set as priority: A, B."). A call link's **Listen live** is unchanged. The rest stands. The text below is as it was decided.

A fireground link (R101, [ADR 0057](0057-several-fireground-channels-in-one-link.md)) and an in-progress call link's **Listen live** (R61, [ADR 0017](0017-call-links-the-page-route-and-the-preview.md)) added their talkgroups "for the session": kept in the tab's `sessionStorage`, listed apart on Listen under "Added for this session" with **Keep**, and gone when the tab closed (R47, [ADR 0008](0008-the-listening-set-and-its-share-link.md)). The owner, 2026-11-29: "it does say added for this session, which I thought was confusing. I don't know where to manage that session. it would be better to just go into the normal session." Asked whether the website should match the Android app, which is changing the same way: "yes, make the website match". So the session additions go, and a link adds to the listening set itself. This supersedes the session part of ADR 0057 and rewrites R47; A15, A16 and A49 check it.

## Summary

| Part | Choice |
|---|---|
| **What a link adds to** | The listening set: saved in the browser's `localStorage` and, signed in, to the account (ADR 0009), as any other change to the set is. A talkgroup already in it is unchanged, priority mark and all. A tile, a chip, All off or Avoid takes it off again, as any other |
| **Which links** | A fireground link, single or several channels; **Listen live** on an in-progress call link's card; and **Listen live** on an in-progress row of Recent calls, which did the same |
| **The notice** | Several channels: "Added to your listening set: A, B, C." and, for those already there, "Already in your listening set: D."; then "Start listening to hear them." One channel: "A is added to your listening set." or "A is in your listening set.", then "Start listening to hear it." The quiet note counting those that aren't available, and "This channel isn't available", are unchanged. A call card in progress: "Listening live. A is added to your listening set." |
| **What goes** | The "Added for this session" section and its **Keep**, the search chip's "Added for this session" note, `sessionStorage["radioarchive.session-additions"]`, and the set "plus the session's additions" that the live feed, Recent calls' default, the basket, a call's page and a conversation each worked out. They all use the set alone |
| **Signed in, as the page opens** | The account's set can take the browser's place after the link has added to it (a matched browser adopts the account's set when the account is read, ADR 0009). What links added on that page then joins the account's set again and is saved, so the link isn't lost to a race |
| **Avoid** | Turns a talkgroup off in the set only; there's nowhere else it can be on. Its `radioarchive:avoided` event's detail is `{call_id, talkgroup, turned_off}`, `turned_off` false for a call heard only through a patch, in place of ADR 0055's `from` |
| **What's left in a tab** | Nothing. A stale `radioarchive.session-additions` from before is ignored and goes with the tab |

## Considered

- **Keep the session additions, with a clearer name.** The owner's trouble was that a second, unnamed set existed at all, with nowhere to manage it; a better label leaves that.
- **Ask before adding.** A fireground link is opened to listen to the job now, and ADR 0057's point was one tap. A question first is a second tap, and the dock's **Start listening** is already the one deliberate step.
- **Mark what a link added, and offer to take it off later.** The set already shows every talkgroup on, as chips, where one tap turns it off. A mark would bring back a second kind of talkgroup in the set, which is what the owner found confusing.
- **Moving a tab's old session additions into the set on upgrade.** They were meant to end with the tab; an upgrade mid-tab is rare, and the next link adds them anyway.

## Consequences

- R47 now says links add to the set. R36, R41, R43 (turning talkgroups off), R61, R101, A15, A16 and A49 lose "for the session".
- The set grows with every job a listener follows from PagerArchive. Turning channels off is theirs to do, on Listen's tiles and chips, as for any talkgroup.
- Partly supersedes ADR 0008 (session additions), ADR 0016 (Recent calls' default and Listen live), ADR 0017 (Listen live), ADR 0051 (the chip's note), ADR 0055 (Avoid's "or the session's additions") and ADR 0057 (the page adding for the session). Each says so at its top.
