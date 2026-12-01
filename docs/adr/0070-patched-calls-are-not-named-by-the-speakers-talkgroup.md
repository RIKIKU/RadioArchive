---
status: accepted
---

# 70. Patched calls aren't named by the speaker's own talkgroup

Date: 2026-12-02

When a dispatcher patches talkgroups together, the system grants every transmission on the patch's supergroup, so a recorded call doesn't say which member talkgroup the speaker was on. [ADR 0060](0060-naming-a-patched-call-by-the-listening-set.md) names a patched call by the listening set instead, and lists "guessing from the unit" under Considered. The open question was whether the radios' **group affiliations**, which the control channel carries, could name the speaker's side often enough to be worth building. Each radio affiliates to the talkgroup it has selected, and keeps that selection while it's patched.

We measured before deciding. The owner approved a temporary measuring plugin on the production recorder (2026-11-30). It recorded every affiliation and location registration it decoded and, for each transmission on a patched call, whether the speaker's last known talkgroup was one of the patch's members. The bar set beforehand: build it only if the speaker's side was known for **over 50%** of transmissions by non-dispatch speakers.

## Result (47 hours, one recorder, one site)

| Measure | Value |
|---|---|
| Patched calls | 6,650 calls, 12,427 transmissions, 14.8 h of speech |
| Affiliations decoded | 51 an hour (2,419). 51% repeated the talkgroup already known for that unit, and only 3.4% changed it |
| Transmissions where the speaker's side was known | **0.5%** |
| The same, leaving out the 5 busiest speakers (likely dispatch) | **0.8%** |
| Speakers whose side was known even once | 15 of 754 (2.0%) |
| Unpatched calls, as a check (speaker known to be on the recorded talkgroup) | 2.5% |

Even on unpatched calls the speaker's talkgroup was known for under 3% of transmissions. So the problem isn't that patches hide the affiliation. Affiliations are simply rare compared with the number of radios talking.

## Decision

**Don't build it.** ADR 0060's listening-set naming stands, and "Patched with …" stays the only patch information on a call. The measuring plugin comes off the recorder.

## Why

- **The numbers are far below the bar.** 0.8% against 50%.
- **The owner's view matches**, 2026-11-30: probably not worth it. Radios announce an affiliation only at power-on or when their channel changes. The dispatch patches are semi-permanent: they're the default and are removed only on very busy days, so a radio's last affiliation is usually long before the call.
- **What would be needed is out of reach.** It would take a long-lived per-radio record kept across recorder restarts, plus every site's control channel, because a speaker at another site affiliates there. Even then it would only cover radios that affiliated recently.

## Considered

- **Keep a per-radio talkgroup record server-side.** This fixes restarts but not other sites or long-running radios. At 2% of speakers ever known, a lasting record wouldn't change the result.
- **Location registrations as a source.** These were 78% of what was known, but they say where a radio is, not what it's selected to, and they didn't raise coverage meaningfully either.
- **Group affiliation queries.** The system sends some, 902 in 47 hours. Answering them is the radios' business, and the answers were already included in the counts above.
