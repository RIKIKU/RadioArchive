---
status: proposed
---

# 68. Fireground links mark their talkgroups priority

Date: 2026-12-01

A fireground link (R101, [ADR 0057](0057-several-fireground-channels-in-one-link.md)) adds its talkgroups to the listening set and leaves one already there as it is, priority mark and all ([ADR 0059](0059-links-add-to-the-listening-set.md)). The owner, 2026-12-01: "The links from PagerArchive should set the channels to priority as well as adding them to the listening set." Someone opening a job's channels from PagerArchive wants that job's calls first, ahead of the rest of a set that may hold a whole district, and priority (R43) is what moves a call to the front of the queue.

## Summary

| Part | Choice |
|---|---|
| **Which links** | Fireground links only, one channel or several. An in-progress call link's **Listen live** (R61), on its card or on Recent calls, adds its talkgroup as before and leaves one already in the set as it is |
| **What happens** | Every available talkgroup the link names is in the set and marked priority. One not in the set is added marked. One in the set without the mark gains it. One already marked stays as it is. Nothing else in the set changes, and nothing is ever unmarked |
| **The notice** | One channel: "A is added to your listening set as priority.", "A is in your listening set, now priority." or "A is in your listening set as priority.", then "Start listening to hear it." Several: "Added to your listening set as priority: A, B.", "Already in your listening set, now priority: C." and "Already in your listening set as priority: D.", each only when it names something, then "Start listening to hear them." |
| **Signed in, as the page opens** | When the account's set takes the browser's place after the link has been read (ADR 0009, ADR 0059), the link's talkgroups join it again marked priority, and one the account's set already holds unmarked gains the mark. Saved to the account a moment later, as any change is |

## Considered

- **Mark only the talkgroups the link adds.** A channel already in the set is just as much the job's channel; leaving it unmarked would rank the job's own traffic below other priority talkgroups depending on what the listener happened to have on.
- **Mark the call link's talkgroup too.** The owner asked about PagerArchive's links. A call link is opened to hear one call, often shared by someone else, and not a job being followed; marking it would quietly change how the listener's queue runs.
- **Take the mark off again when the job ends.** Nothing tells the radio a job has ended, and a mark the radio takes off by itself is a second, hidden kind of priority. Unmarking is the listener's, as for any talkgroup: a chip's star or long press.

## Consequences

- R47 keeps "a talkgroup already in the set is unchanged, priority mark and all" for call links and makes fireground links the exception; R101, A15 and A49 say the link marks priority.
- The priority list grows with every job a listener follows from PagerArchive, as the set does (ADR 0059). Taking marks off is theirs to do.
- Partly supersedes ADR 0059's "A talkgroup already in it is unchanged" and its fireground notice wording, for fireground links.
