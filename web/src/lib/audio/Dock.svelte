<script lang="ts">
	// The dock's player (SPEC.md R44, R45, R81; ADR 0012, 0048, 0051), in
	// ArchiveUx's frame dock: Start listening, then live listening's
	// controls. What's playing is shown at the top of the page, in the
	// now-playing display (NowPlaying.svelte, ADR 0051): the dock holds only
	// the controls, so its height never changes while listening.
	//
	// Controls (R44; ADR 0048, 0051, 0055), in this order: Pause or Resume,
	// Previous, Skip, Catch up, Hold, Avoid, Stop, then Share (R45, ADR 0017)
	// and Add to basket (ADR 0018), which act on the playing call, as Avoid
	// does. Previous is the skip icon facing the other way. Catch up is
	// always there, enabled only when behind: calls queued, or the call
	// playing further back than Live allows (and not a delayed talkgroup's).
	// Each control has its name in words beside its icon when there's room
	// for them all in one row, and a short name under its icon when there
	// isn't. When even the short names don't fit (a narrow window, a phone),
	// Share and Add to basket go in an Actions menu, which opens upwards; on
	// a phone Stop listening goes in it too (ADR 0055).
	//
	// What comes and goes, Previous's "Back 3 calls…" and what an Actions
	// menu's action did, shows in a small label above the controls, over
	// the page rather than in a line of its own, so the dock doesn't grow
	// while it shows.
	//
	// A call replayed from recent calls (R46; ADR 0016) shows first, with
	// its own Stop, Share and Add to basket, whether live listening is
	// paused or never started; on a phone they're laid out as live
	// listening's are. Several played in turn (Play all, play from here: ADR
	// 0023) show which call of them is playing, and when it started.
	//
	// A patched call (R16; ADR 0060) is named, in the controls' labels and
	// the replay's details, by the talkgroup in the listening set that made
	// it play, or for a replay by the talkgroups its list followed; the
	// replay's details say what it's patched with too.
	//
	// During a replay the dock stacks: the replay first, then live
	// listening's controls. On a phone (ADR 0023, "On a phone") the replay's
	// name sits beside its controls and the rest under both. On a desktop
	// the replay's details and controls share its row; they no longer sit
	// beside live listening's, which need the room for nine controls (ADR
	// 0051).
	import { Icon, MoreActions } from 'archiveux/components';
	import { LIVE_WITHIN } from 'archiveux/live.js';
	import type { Player, CallInfo } from './player.svelte.ts';
	import type { Avoid } from './avoid.svelte.ts';
	import { dockIcons } from './icons.ts';
	import { shownOf } from './named.svelte.ts';
	import ShareButton from '#lib/share/ShareButton.svelte';
	import AddToBasket from '#lib/basket/AddToBasket.svelte';
	import { callLink, copyText } from '#lib/share/link.ts';
	import { basketState } from '#lib/basket/state.svelte.ts';
	import { pageTheme } from '#lib/artwork.svelte.ts';
	import { ledFill, ledName, lit } from '#lib/led.ts';
	import type { ResumeListening } from '#lib/homescreen/resume.svelte.ts';

	const look = pageTheme();

	let { player, avoid, resume }: { player: Player; avoid: Avoid; resume?: ResumeListening } = $props();

	// Stop listening, by the listener: on an iPhone, nothing to resume when
	// the app opens again (R127; ADR 0071).
	function stopListening() {
		player.stop();
		resume?.stopped();
	}

	const basket = basketState();
	// Behind the radio: calls waiting, or the call playing further back than
	// Live allows. A delayed talkgroup's call is behind on purpose.
	const behind = $derived(player.queued > 0 || (!!player.playing && !player.playing.delayMinutes && player.position.behind > LIVE_WITHIN));

	// What an Actions menu's action did, above the controls or in the
	// replay's details (the menu closes).
	let said: { where: 'player' | 'replay'; text: string } | undefined = $state();
	let saidTimer: ReturnType<typeof setTimeout> | undefined;
	function say(where: 'player' | 'replay', text: string) {
		clearTimeout(saidTimer);
		said = { where, text };
		saidTimer = setTimeout(() => (said = undefined), 4000);
	}
	async function shareCall(where: 'player' | 'replay', id: string) {
		say(where, (await copyText(callLink(id))) ? 'Link copied' : "Couldn't copy the link");
	}
	function basketCall(where: 'player' | 'replay', id: string) {
		if (basket.has(id)) {
			basket.remove(id);
			say(where, 'Taken out of the basket');
		} else {
			basket.add(id);
			say(where, basket.has(id) ? 'Added to the basket' : 'The basket is full');
		}
	}

	const c = $derived(player.playing);
	const r = $derived(player.replay.call);
	// A patched call by the talkgroup that made it play (ADR 0060).
	const cName = $derived(c ? shownOf(c).talkgroup.name : '');
	const rShown = $derived(r ? shownOf(r) : undefined);
	const clock = (s: number) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
	const unitOf = (i: CallInfo) => (i.unit ? i.unit.name || String(i.unit.id) : 'Unit unknown');
</script>

{#snippet actions(where: 'player' | 'replay', id: string, name: string)}
	<span class="wide-only"><ShareButton callId={id} label={name} icon /><AddToBasket callId={id} label={name} icon /></span>
	<span class="phone-only dock-more">
		<MoreActions label="More actions: {name}" text="Actions">
			<button type="button" onclick={() => shareCall(where, id)}><Icon svg={dockIcons.share} />Share link</button>
			<button type="button" aria-pressed={basket.has(id)} onclick={() => basketCall(where, id)}
				><Icon svg={dockIcons.basket} />{basket.has(id) ? 'Take out of basket' : 'Add to basket'}</button
			>
		</MoreActions>
	</span>
{/snippet}

<div class="stack" class:replaying={!!r}>
{#if r}
	<div class="replay" data-replay={r.callId}>
		<div class="what" aria-live="polite">
			<p class="np-name">
				<span class="replay-mark">Replaying</span>
				{#if lit(rShown?.talkgroup)}<span class="led" data-led={ledName(rShown?.talkgroup)} style:background={ledFill(rShown?.talkgroup, look)} aria-hidden="true"></span>{/if}
				<span class="tg">{rShown?.talkgroup.name}</span>{#if rShown?.talkgroup.groups?.[0]}<span class="group">{rShown.talkgroup.groups[0]}</span>{/if}
			</p>
			<p class="meta np-unit">
				{#if rShown?.patchedWith}<span class="patched">{rShown.patchedWith}</span><span class="sep" aria-hidden="true">·</span>{/if}
				<span class="unit">{unitOf(r)}</span>{#if r.system}<span class="sep" aria-hidden="true">·</span><span class="system">{r.system.name}</span>{/if}
				<span class="sep" aria-hidden="true">·</span><span class="elapsed"><span class="visually-hidden">{'Played '}</span>{clock(player.replay.elapsed)}</span>
				{#if player.replay.list}{@const l = player.replay.list}<span class="sep" aria-hidden="true">·</span><span class="list">{l.name}: call {l.at} of {l.more ? `at least ${l.of}` : l.of}</span
					>{#if l.when}<span class="sep" aria-hidden="true">·</span><span class="when"><span class="visually-hidden">{'Started '}</span>{l.when}</span>{/if}{/if}
				{#if said?.where === 'replay'}<span class="said" role="status">{said.text}</span>{/if}
			</p>
		</div>
		<div class="controls" role="group" aria-label="Replay controls">
			<button type="button" class="secondary" onclick={() => player.replay.stop()}
				><Icon svg={dockIcons.stop} /><span class="label">Stop<span class="long">{' replay'}</span></span></button
			>
			{@render actions('replay', r.callId, rShown?.talkgroup.name ?? '')}
		</div>
	</div>
{:else if player.replay.failure}
	<p class="error replay-failed" role="alert">{player.replay.failure}</p>
{/if}
{#if player.phase === 'stopped'}
	<div class="idle">
		<!-- Live listening went away unasked (iOS closed the app, R127): one
		     tap starts it again, as Start listening does. -->
		<button type="button" class="start" onclick={() => player.start()}><Icon name="play" />{resume?.offered ? 'Resume listening' : 'Start listening'}</button>
		{#if player.failure}
			<p class="error" role="alert">{player.failure}</p>
		{:else if resume?.offered}
			<p class="meta">You were listening when the app closed.</p>
		{:else}
			<p class="meta">Hear your listening set live.</p>
		{/if}
	</div>
{:else}
	<div class="player" data-decoder={player.path ?? ''} data-hold={player.hold ? 'on' : 'off'} data-paused={player.paused ? 'yes' : 'no'}>
		<!-- What comes and goes, over the page above the controls: always in
		     the page, so it's announced as it changes, and never a line of its own. -->
		<p class="said-place" role="status">
			{#if player.stepsBack}<span class="said">Back {player.stepsBack} {player.stepsBack === 1 ? 'call' : 'calls'}…</span>{/if}
			{#if said?.where === 'player'}<span class="said">{said.text}</span>{/if}
		</p>
		<div class="bar">
			<div class="controls" role="group" aria-label="Player controls">
				{#if player.paused}
					<button type="button" class="secondary" onclick={() => player.resume()}><Icon name="play" /><span class="label">Resume</span></button>
				{:else}
					<button type="button" class="secondary" onclick={() => player.pause()}><Icon name="pause" /><span class="label">Pause</span></button>
				{/if}
				<button type="button" class="secondary" disabled={!player.canPrevious} onclick={() => player.previous()}
					><span class="flip"><Icon name="skip" /></span><span class="label">Previous</span></button
				>
				<button type="button" class="secondary" disabled={!c} onclick={() => player.skip()}><Icon name="skip" /><span class="label">Skip</span></button>
				<button type="button" class="secondary" disabled={!behind} onclick={() => player.catchUp()}
					><Icon svg={dockIcons.catchUp} /><span class="label">Catch up<span class="visually-hidden">{' to live'}</span></span></button
				>
				<button type="button" class="secondary" aria-pressed={!!player.hold} disabled={!c && !player.hold} onclick={() => player.setHold(!player.hold)}
					><Icon svg={dockIcons.hold} /><span class="label">Hold</span></button
				>
				<button type="button" class="secondary" disabled={!c} onclick={() => avoid.avoid()}
					><Icon svg={dockIcons.avoid} /><span class="label">Avoid<span class="visually-hidden">{c ? ` ${cName}` : ''}</span></span></button
				>
				<button type="button" class="secondary bar-stop" onclick={stopListening}
					><Icon svg={dockIcons.stop} /><span class="label">Stop<span class="long">{' listening'}</span></span></button
				>
				<!-- Share and Add to basket in the bar while there's room for
				     every control's short name in one row, else in Actions,
				     where Stop listening goes on a phone (ADR 0055). -->
				{#if c}<span class="wide-only bar-wide"><ShareButton callId={c.callId} label={cName} icon /><AddToBasket callId={c.callId} label={cName} icon /></span>{/if}
				<span class="phone-only dock-more bar-narrow" class:stop-only={!c}>
					<MoreActions label={c ? `More actions: ${cName}` : 'More actions'} text="Actions">
						{#if c}
							<button type="button" onclick={() => shareCall('player', c.callId)}><Icon svg={dockIcons.share} />Share link</button>
							<button type="button" aria-pressed={basket.has(c.callId)} onclick={() => basketCall('player', c.callId)}
								><Icon svg={dockIcons.basket} />{basket.has(c.callId) ? 'Take out of basket' : 'Add to basket'}</button
							>
						{/if}
						<button type="button" class="menu-stop" onclick={stopListening}><Icon svg={dockIcons.stop} />Stop listening</button>
					</MoreActions>
				</span>
			</div>
		</div>
	</div>
{/if}
</div>

<style>
	/* Desktops: not drawn, so what's in it sits in the frame's dock row. */
	.stack {
		display: contents;
	}
	/* A replay, on a desktop as on a phone: above live listening, so the
	   bar's nine controls keep their room (ADR 0051). */
	.stack.replaying {
		display: flex;
		flex: 1 1 auto;
		flex-direction: column;
		align-items: stretch;
		gap: var(--space-xs);
		min-width: 0;
	}
	.replay {
		display: flex;
		flex: 1 1 100%;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-xs) var(--space-lg);
		min-width: 0;
		padding-bottom: var(--space-xs);
		border-bottom: var(--border-width) solid var(--border);
	}
	.replay p,
	.replay-failed {
		margin: 0;
	}
	.replay-failed {
		flex: 1 1 100%;
	}
	.replay-mark {
		padding: var(--badge-pad-y) var(--badge-pad-x);
		border-radius: var(--radius-badge);
		background: var(--accent-soft);
		color: var(--accent-soft-fg);
		font-size: var(--text-sm);
	}
	.idle,
	.player {
		display: flex;
		flex: 1 1 auto;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-sm) var(--space-lg);
		min-width: 0;
	}
	.idle p {
		margin: 0;
	}
	.start {
		gap: var(--space-xs);
	}
	.player {
		position: relative;
	}
	/* Over the page, just above the controls, and only as wide as its words. */
	.said-place {
		position: absolute;
		bottom: calc(100% + var(--space-sm));
		left: 0;
		display: flex;
		gap: var(--space-sm);
		margin: 0;
		font-size: var(--text-sm);
		pointer-events: none;
	}
	.said-place:empty {
		display: none;
	}
	.said {
		padding: var(--badge-pad-y) var(--badge-pad-x);
		border-radius: var(--radius-badge);
		background: var(--surface-2);
		color: var(--fg);
	}
	.what {
		flex: 1 1 auto;
		min-width: 0;
	}
	.np-name {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0 var(--space-xs);
		font-weight: var(--weight-strong);
		overflow-wrap: anywhere;
	}
	.group {
		color: var(--muted);
		font-weight: var(--weight-normal);
	}
	.group::before {
		content: '·';
		margin-right: var(--space-xs);
	}
	.np-unit {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-xs);
	}
	.elapsed {
		font-variant-numeric: tabular-nums;
	}
	.meta {
		color: var(--muted);
		font-family: var(--font-meta);
		font-size: var(--text-sm);
	}
	/* Live listening's controls, on a line of their own, measured: in one
	   row with their names beside their icons when there's room for all of
	   them, else with short names under their icons (below). */
	.bar {
		container: dock-controls / inline-size;
		flex: 1 1 100%;
		min-width: 0;
	}
	.controls {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-xs);
	}
	.controls button {
		gap: var(--space-xs);
	}
	/* Hold is on: the pressed button says so as well as the display's "Hold on". */
	.controls button[aria-pressed='true'] {
		background: var(--accent-soft);
		border-color: var(--accent);
		color: var(--accent-soft-fg);
	}
	.sep {
		color: var(--muted);
	}
	/* Previous: the skip icon, facing the other way. */
	.flip {
		display: inline-flex;
		transform: scaleX(-1);
	}
	.wide-only {
		display: contents;
	}
	/* What Share and Add to basket did shows above them, so the row never
	   grows or wraps while it shows. */
	.wide-only :global(.share),
	.wide-only :global(.add) {
		position: relative;
	}
	.wide-only :global(.done) {
		position: absolute;
		bottom: calc(100% + var(--space-2xs));
		/* Lined up with the button's end: Add to basket is the row's last,
		   at the dock's edge, and its words are wider than it. */
		right: 0;
		padding: var(--badge-pad-y) var(--badge-pad-x);
		border-radius: var(--radius-badge);
		background: var(--surface-2);
		color: var(--fg);
		white-space: nowrap;
	}
	.phone-only {
		display: none;
	}
	/* Stop listening is in the bar but on a phone (below). */
	.menu-stop {
		display: none;
	}
	/* The dock is at the foot of the screen: Actions opens upwards. */
	.dock-more :global(.more-actions .panel.end) {
		top: auto;
		bottom: 100%;
		margin-top: 0;
		margin-bottom: var(--space-2xs);
	}
	/* Not room for nine short names in one row (a narrow desktop window, a
	   phone): Share and Add to basket go in Actions (ADR 0055). Add to
	   basket's short name needs about 5rem to stay on one line. */
	@container dock-controls (width < 48rem) {
		.bar-wide {
			display: none;
		}
		.bar-narrow,
		.bar-narrow :global(.more-actions),
		.bar-narrow :global(.has-tip) {
			display: flex;
			flex: 1 1 0;
			min-width: 0;
		}
		/* With no call, Actions would hold nothing but on a phone. */
		.bar-narrow.stop-only {
			display: none;
		}
	}
	/* Not room for every control's name beside its icon in one row: each
	   shows a short name under its icon, and they share the row. Stop's
	   whole name is still read out. */
	/* The row with names beside the icons is about 76rem wide (with Resume,
	   Catch up and Avoid), so a desktop of 1,280 px or 1,600 px beside the
	   side menu has the short names; the margin covers each browser's
	   fonts (ADR 0055; 72rem before Avoid). */
	@container dock-controls (width < 80rem) {
		.controls {
			flex-wrap: nowrap;
			gap: var(--space-2xs);
		}
		.controls > button,
		.wide-only :global(button),
		.dock-more :global(button.toggle) {
			flex: 1 1 0;
			flex-direction: column;
			gap: var(--space-3xs);
			min-width: 0;
			width: auto;
			padding: var(--space-2xs) var(--space-3xs);
			font-size: var(--text-xxs);
			font-weight: var(--weight-normal);
		}
		.wide-only :global(.share),
		.wide-only :global(.add) {
			display: flex;
			flex: 1 1 0;
			min-width: 0;
		}
		.wide-only :global(.share > button),
		.wide-only :global(.add > button) {
			width: 100%;
		}
		.long {
			position: absolute;
			width: var(--hidden-size);
			height: var(--hidden-size);
			margin: calc(-1 * var(--hidden-size));
			overflow: hidden;
			clip: rect(0, 0, 0, 0);
			white-space: nowrap;
		}
	}
	/* Phones: the controls across the width, short names under their icons;
	   Share and Add to basket in the Actions menu. */
	@media (max-width: 47.99rem) {
		/* Seven controls at 375 px: each as wide as its short name (on one
		   line) and at least a target, sharing what's left, rather than seven
		   equal shares that "Previous" and "Catch up" overflow. */
		.controls {
			flex: 1 1 100%;
			flex-wrap: nowrap;
			justify-content: space-between;
		}
		.bar .controls {
			gap: var(--space-3xs);
		}
		.bar .controls > button,
		.bar .controls > .phone-only {
			flex: 1 1 auto;
			min-width: var(--target);
		}
		.bar .controls .label {
			white-space: nowrap;
		}
		.wide-only {
			display: none;
		}
		.phone-only {
			display: flex;
			flex: 1 1 0;
			min-width: 0;
		}
		.dock-more :global(.more-actions),
		.dock-more :global(.has-tip) {
			display: flex;
			flex: 1 1 0;
			min-width: 0;
		}
		/* Eight controls don't fit 375 px: Stop listening, pressed once a
		   session, and never in a hurry since Pause silences at once, goes in
		   Actions, which is always there now (ADR 0055). */
		.controls > .bar-stop {
			display: none;
		}
		.bar-narrow.stop-only {
			display: flex;
		}
		.menu-stop {
			display: flex;
		}
		/* The replay's Stop and Actions as live listening's controls are. */
		.replay .controls > button,
		.replay .dock-more :global(button.toggle) {
			flex: 1 1 0;
			flex-direction: column;
			gap: var(--space-3xs);
			min-width: 0;
			width: auto;
			padding: var(--space-2xs) var(--space-3xs);
			font-size: var(--text-xxs);
			font-weight: var(--weight-normal);
		}
		.replay .long {
			position: absolute;
			width: var(--hidden-size);
			height: var(--hidden-size);
			margin: calc(-1 * var(--hidden-size));
			overflow: hidden;
			clip: rect(0, 0, 0, 0);
			white-space: nowrap;
		}
		/* The replay above live listening, across the width. */
		.stack {
			display: flex;
			flex: 1 1 auto;
			flex-direction: column;
			align-items: stretch;
			gap: var(--space-xs);
			min-width: 0;
		}
		/* The replay: its badge, name and group beside its two controls; the
		   rest under both, across the width, wrapping between its parts. */
		.replay {
			position: relative;
			display: block;
		}
		.replay .np-name {
			min-height: var(--target);
			padding-right: calc(2 * var(--target) + 2 * var(--space-md) + 2 * var(--space-xs));
		}
		.replay-mark,
		.replay .led {
			flex: none;
		}
		.replay .tg {
			min-width: 0;
		}
		/* Beside the controls, the name and the group each move to the next
		   line whole when there's no room; a group longer than the line is
		   shortened with an ellipsis, a name wraps. Both are read out whole. */
		.replay .group {
			max-width: 100%;
			min-width: 0;
			overflow: hidden;
			text-overflow: ellipsis;
			white-space: nowrap;
		}
		.replay .np-unit > span {
			white-space: nowrap;
		}
		.replay .controls {
			position: absolute;
			top: 0;
			right: 0;
			flex: none;
			width: calc(2 * var(--target) + 2 * var(--space-md) + var(--space-xs));
		}
		/* Live listening's controls under a replay. */
		.replaying .player {
			gap: var(--space-xs);
		}
	}
</style>
