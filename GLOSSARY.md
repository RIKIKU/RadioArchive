# RadioArchive

Self-hosted live listening and archive for trunked radio systems recorded by trunk-recorder; a companion to PagerArchive.

## Language

**Call**:
An exchange on a talkgroup from its first key-up until the talkgroup goes idle; it may hold transmissions from several units.
_Avoid_: Recording, clip

**Conversation**:
Calls a listener groups together to hear an exchange in order, often because each side of it is a separate call.
_Avoid_: Thread, exchange, call group

**Story**:
Conversations a listener groups together to follow one incident from start to finish, over hours, days or weeks.
_Avoid_: Job, incident, case

**Transmission**:
One unit's key-up within a call, from press to release of its push-to-talk.
_Avoid_: Call, over, burst

**Live call**:
A call heard while it is still in progress, its audio arriving as the radio receives it rather than after the call ends.
_Avoid_: Stream, real-time call

**Recording**:
The finished audio of a call, kept in the archive once the call ends.
_Avoid_: Call file, upload

**Delay budget**:
How far a live call may trail the radio: from the recorder plugin's first PCM packet of a call to the browser's first decoded frame of it, p95 under 2 s.
_Avoid_: Latency, lag

**Retention period**:
How long a call and its recording are kept, in days, before the nightly job deletes them; the same for every talkgroup, hidden ones included.
_Avoid_: TTL, expiry, archive period

**Deletion moment**:
When the nightly job will delete a call: the first nightly run after the call's start plus the retention period. A basket item counts down to it.
_Avoid_: Expiry, expiry date, TTL

**Retention shortened**:
Recordings deleted before their retention period is over, oldest first, because the recordings volume ran low on free space.
_Avoid_: Purge, eviction, early expiry

**Talkgroup**:
A P25 trunked-radio group that calls are made on; the unit of what a listener chooses to hear.
_Avoid_: Channel, frequency

**Patch**:
Talkgroups joined for a time so that one call is heard on all of them at once. The call is recorded once, on one of them (on Motorola, the supergroup the patch is granted on); a listener sees it named by the one in their listening set that made it play, patched with the others.
_Avoid_: Link, merge, simulselect

**Hidden talkgroup**:
A talkgroup whose calls are recorded but never streamed or played to the public.
_Avoid_: Private talkgroup, blocked talkgroup

**Ignored talkgroup**:
A talkgroup whose calls are not recorded at all.
_Avoid_: Blacklisted talkgroup, rejected talkgroup

**Quiet talkgroup**:
A public talkgroup not heard within the quiet window (7 days unless an admin changes it), counting only the time its system's recorders were receiving, so listeners' lists leave it out until its next call brings it back. Worked out, never set, and only a view: it stays in a listening set and plays, unlike a hidden talkgroup. Always show, on the talkgroup or its tag, keeps one from ever being quiet. Not the recorder signal quiet, which is a recorder with no calls.
_Avoid_: Dormant, inactive, dead talkgroup

**Unreviewed talkgroup**:
A talkgroup created automatically the first time a call is heard on it, which no admin has named or checked yet.
_Avoid_: Unknown talkgroup, placeholder

**Last heard**:
When a call was last heard on a talkgroup, as its own talkgroup or in its patch, including calls refused because the talkgroup is ignored; kept after retention deletes the calls.
_Avoid_: Last seen, last active

**Tag**:
The one label a talkgroup carries for the kind of traffic on it, such as dispatch or tactical.
_Avoid_: Category, type

**Group**:
A label for whose or where a talkgroup is, such as an agency or region; a talkgroup can be in several groups.
_Avoid_: Folder, category

**LED colour**:
The colour of the small mark beside a talkgroup's name while its call plays, set on the talkgroup, its tag, a group or its system: one of the eight **presets** (ArchiveUx's named colours) or any hex colour. A hex colour keeps its hue, and is **adjusted** (made lighter or darker, only as far as needed) in a look and theme where it would fall under 3:1 on the page. The name beside it is always the cue; the mark only adds to it.
_Avoid_: Tag colour, highlight, badge colour

**Region**:
A named place a talkgroup can name, such as a fire service's district, from a GeoJSON file the admin uploads; its map is the talkgroup's picture when it has none of its own. A region is a place on the map; a group is a label, which may also be named for a place.
_Avoid_: Area, zone, district (one kind of region), group (that's a label)

**Call artwork**:
The picture a call shows: on the phone's media card, where Android Auto puts it behind the title as music apps' album art, and small beside the name on the now-playing display. It's the talkgroup's own picture, else its region's map, else its group's picture, else a tile of its group's initials; never blank. A patched call whose talkgroups name two or more regions shows a patch map instead.
_Avoid_: Icon, thumbnail, album art (that's music's), avatar

**Region map**:
A region's picture, drawn by the server in the app's colours, light and dark: the region filled, its neighbouring regions outlined, and zoomed out far enough to show the land's outer edge (a state's border or coast) or half a neighbour, so a listener can place it at a glance.
_Avoid_: Tile (a map service's), map tile

**Patch map**:
A patched call's picture when the talkgroups of its patch name two or more different regions: one region map of them all, each filled with its borders showing, framed about them together. It's the call's, from its own patch, so the next call, unpatched, shows its talkgroup's map again.
_Avoid_: Combined map, multi-region map

**Map credit**:
The map data's licence attribution, such as "Map data © State of Example, CC BY 4.0", which the admin gives with the regions and which shows wherever a region map does.
_Avoid_: Copyright notice, licence (the credit names it)

**Unit**:
A radio heard on calls, identified by its radio ID and named by an alias.
_Avoid_: Radio, user, source

**Alias request**:
A signed-in person's request that an admin add, change or delete one radio's alias, with an optional note. It waits until an admin approves it (applied exactly as made) or rejects it with feedback, or its owner withdraws it; deleting the radio's unit closes it as "unit deleted". The page says "suggest".
_Avoid_: Suggestion (in the code and docs), change request, ticket

**Changed since requested**:
The mark on a waiting change or deletion whose radio's alias has changed since the request was made or last edited; the admin sees the alias now beside the one asked for.
_Avoid_: Stale, out of date

**Alias history**:
Every change to one radio's own alias, whoever made it and however: what changed, who made or approved it, who asked for it, how and when. Shown to admins only, kept with no time limit, and outliving the unit. Not the audit log, which is pruned and records every admin change.
_Avoid_: Audit log (that's every change, for a period), changelog

**Fireground channel**:
A talkgroup used for firefighting operations at an incident, as opposed to a dispatch channel; the term a page uses when it names one, by its number.
_Avoid_: Fireground talkgroup, ops channel

**Shown name**:
The name listeners see for a talkgroup: its name, else its label, with its fireground channel number added when the name doesn't hold it ("FGD 540" for one named just "Fireground", "Strike Team 540" otherwise). An admin sets the name; the shown name follows from it.
_Avoid_: Display name, alias (a unit's)

**Fireground link**:
A link shown with a page that names a fireground channel, which opens the radio and adds that channel's talkgroup to the listener's listening set, marked priority, where it stays like any other. One link can name several channels, such as a page's dispatch channel and its fireground channels, and adds them all at once.
_Avoid_: Listen link, radio link

**Call link**:
A link to one call, shared from recent calls or now playing, which opens the radio at that call's call card; a link to a call that isn't available looks the same whatever the reason.
_Avoid_: Permalink, call URL

**Call card**:
What a call link opens: the call's talkgroup, start, duration and units, with Play, Download and Share, or live listening while the call is in progress.
_Avoid_: Call details, call page

**Conversation link**:
A link to a conversation, shared from the basket, carrying its name, note and calls, which opens them as call cards in order with Play all; calls that aren't available are left out without a word.
_Avoid_: Shared basket, playlist link

**Listening set**:
The talkgroups a listener keeps on to hear live calls from; saved per listener, and added to by fireground links and by listening live from a call link.
_Avoid_: Selection, favourites, scan list

**Priority talkgroup**:
A talkgroup in a listener's listening set whose calls go ahead of others waiting to be heard, without cutting off the call already playing.
_Avoid_: Favourite, preempt, emergency talkgroup

**Speaker stream**:
A listening set as one sound that never ends, calls back to back with silence between them, which a network speaker plays from its URL; a signed-out listener like any other. While Play on a speaker is being tried out, its link carries a token proving a listener it's open to made it.
_Avoid_: Radio station, broadcast, feed (that's the live feed), cast link

**Feature being tried out**:
A feature in production but hidden until it's ready, with one setting for who can see it: Off, Admins, Chosen testers or Everyone. Declared in the code; gone from the Features page once it's open for good.
_Avoid_: Feature flag, toggle, beta

**Chosen tester**:
An account an admin picked to see a feature being tried out while it's at Chosen testers; admins always count as testers.
_Avoid_: Beta tester, early-access user

**Hold**:
A listener's temporary narrowing to only the talkgroup of the call playing now, lasting until they release it; it leaves the listening set unchanged.
_Avoid_: Lock, pin, solo

**Avoid (a talkgroup)**:
One press that turns the playing call's talkgroup off in the listening set, as switching it off would, and skips the call; its calls waiting to be heard go with it, and Undo turns it back on for a few seconds after. Unlike hold, it changes the listening set, and it lasts.
_Avoid_: Mute, block, skip talkgroup, blacklist

**Now-playing display**:
The fixed panel at the top of the Listen page that shows the call playing, or the last one heard, in fields that never move; on other pages it shrinks to one line while listening. The player's controls are in the dock, apart from it.
_Avoid_: Now playing bar, LCD, header (the frame's top bar)

**Replay**:
Playing a call from the archive because a listener chose it, apart from live listening, which waits meanwhile and carries on by itself afterwards.
_Avoid_: Playback (that's any call's audio), rewind, catch-up

**Play from here**:
A replay of a call and then the calls that started after it, in time order, until the moment it was pressed.
_Avoid_: Play next, autoplay, continue

**Home-screen app**:
The radio's own website added to an iPhone's or iPad's Home Screen from Safari: the same address and pages, opened full screen from its icon, playing on in the background with the lock screen's controls.
_Avoid_: iOS app, iPhone app (there's none), PWA (in what listeners read)

**Download basket**:
The calls a listener has marked, and the conversations they've grouped them into, kept to download later.
_Avoid_: Cart, queue, playlist

**Account**:
Someone who has signed in to the radio at least once, as the radio records them: who they are in Authentik, their role and their status.
_Avoid_: User, profile, login

**Admin**:
An account whose role is admin and whose status is active, in the radio's own records; being an admin of anything else, PagerArchive or Authentik included, doesn't make one.
_Avoid_: Superuser, operator, moderator

**First admin**:
The account that signs in with the deployment's configured initial admin address, proven by Authentik, while no admin exists.
_Avoid_: Owner, root, bootstrap admin

**Disabled account**:
An account an admin has switched off: signed out of the radio at once, refused at sign-in, and switched off in Authentik too, keeping everything it had until an admin enables it again. Listening without signing in is the same for it as for anyone.
_Avoid_: Banned, blocked, suspended (PagerArchive's word for the same is deactivated)

**Deleting an account**:
An admin removing an account for good: its record, its saved settings, its sessions and, standalone, its Authentik user. Beside PagerArchive the shared Authentik user stays, so the person keeps their PagerArchive sign-in and signing in again starts a new account. The audit log keeps who it was.
_Avoid_: Purging, erasing

**Audit log**:
The radio's record of every change an admin makes: who made it, how (browser, module or import), when, and each changed field before and after. Kept for its own period (two years unless an admin changes it), never rewritten, and read only by admins; the nightly run deletes older entries and records how many went.
_Avoid_: History, activity log, changelog

**Setup**:
Everything an admin has set up: systems, their talkgroups and units, groups and tags, with every setting they hold. Not recorders, attachments, accounts or calls. The export writes it whole; the import merges it in.
_Avoid_: Config, catalogue (the catalogue is the public's part of it)

**Import preview**:
What an import would do, row by row (new, changed with the fields, unchanged, kept, skipped and why), worked out without changing anything, and fingerprinted as its **plan**. An import applies only with the plan of a preview that still holds.
_Avoid_: Dry-run report, diff

**Update (an import's)**:
An import asked to make what exists take every field the file gives otherwise, not just a talkgroup's label, name, tag, groups, fireground channel number and sort order. Even then a talkgroup's state and unreviewed never change: an old file can't make a hidden talkgroup public.
_Avoid_: Overwrite, sync

**Placeholder row**:
A row in an imported file whose label is just its talkgroup ID, as trunk-recorder's files carry for talkgroups nobody named. The import skips it.
_Avoid_: Unreviewed talkgroup (that's a talkgroup the radio made itself)

## Deployment

**Combined deployment**:
RadioArchive and PagerArchive deployed together so a user moves between them as if they were one app, while each remains deployable on its own. They share one Authentik; each keeps its own database and backups ([ADR 0066](docs/adr/0066-the-combined-deployments-sign-in-sign-out-and-shared-host.md)).
_Avoid_: Suite, merged app

**System**:
One trunked radio network whose talkgroups and units are numbered together; recorders feed calls into it.
_Avoid_: Site, network

**Recorder**:
One trunk-recorder installation capturing one or more systems; a deployment may have several, each hearing different calls.
_Avoid_: Scanner, receiver, site

**Recorder client**:
The RadioArchive program that runs beside a recorder and sends its live calls and recordings to the server.
_Avoid_: Uploader, agent, feeder

**Recorder plugin**:
The small part of RadioArchive that runs inside trunk-recorder and hands each call to the recorder client.
_Avoid_: Streamer, simplestream

**Recorder signal**:
One of three ways the server notices a recorder has stopped: disconnected (its client's connection has dropped), deaf (trunk-recorder is down, or an attached system's control channel is lost) and quiet (no calls for an admin-set time).
_Avoid_: Alarm, health check, status

**Recorder notice**:
What every listener sees once a recorder has been disconnected or deaf for a while: "Some talkgroups aren't being received right now". It names no recorder or talkgroup, and quiet never raises it. A listener can put it away, and it goes by itself after 10 s; it shows again at the next outage.
_Avoid_: Outage banner, recorder alert

**Attachment**:
An admin's link from one recorder's system, as trunk-recorder names it (its `shortName`), to the system its calls are filed under.
_Avoid_: Mapping, binding, assignment

**Overlapping calls**:
Two recorders' calls on the same system and talkgroup whose times overlap: both recorded the same call, so their coverage overlaps. The Recorders page counts them over the last 24 hours; both copies are kept.
_Avoid_: Duplicates, double calls

**Monitoring stack**:
The shared site service (Alloy, Prometheus, Loki, Grafana) that RadioArchive and PagerArchive both send their metrics, alerts and logs to. Its files come from PagerArchive's release; each app drops its own into its include folders ([ADR 0042](docs/adr/0042-alerts-and-dashboards-in-the-shared-monitoring-stack.md)).
_Avoid_: PagerArchive's monitoring stack, Grafana stack

**Reception record**:
One log record in the monitoring stack's Loki for one call, saying how well its recorder decoded it: decode errors, spikes, seconds of audio and tuning error, with the call's ID. Admins open it from the call's card. Many errors mean an odd sound was reception; none, that it was in the transmission itself ([ADR 0073](docs/adr/0073-each-calls-reception-in-loki.md)).
_Avoid_: Call quality row, signal report
