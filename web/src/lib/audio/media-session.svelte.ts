// The lock screen's and Control Centre's controls and what they show (the
// Media Session; SPEC.md R127, ADR 0071), wherever the players' audio is
// carried by an <audio> element (output.ts): an iPhone or iPad. Elsewhere
// it's left alone, so desktops and Android browsers stay as they were.
//
// - Play: Resume, as the dock's.
// - Pause: Pause, as the dock's, which pauses the carrying element as well
//   as the context (ADR 0071). A call being replayed stops, and live
//   listening stays paused (Player.pauseAll).
// - Next: Skip, as the dock's.
// - No Previous: its handler is null, so the lock screen offers none.
// - What shows: the call playing (or being replayed), named as the dock
//   names it (ADR 0060), with its picture (ADR 0061, 0063) in the page's
//   theme; "Listening live" with the app's icon between calls; nothing
//   once listening stops.
//
// Call it while a component starts (it uses $effect); it lets go of the
// handlers when that component goes.
import { find } from '#lib/listening/set.ts';
import { sharedCatalogue } from '#lib/listening/catalogue.svelte.ts';
import { artworkURL, pageTheme } from '#lib/artwork.svelte.ts';
import { onDestroy } from 'svelte';
import { shownOf } from './named.svelte.ts';
import { outputPath } from './output.ts';
import type { CallInfo, Player } from './player.svelte.ts';

/** The app's icon, for the lock screen between calls. */
export const APP_ICON = '/icons/icon-512.png';

const ACTIONS: MediaSessionAction[] = ['play', 'pause', 'nexttrack', 'previoustrack'];

const abs = (u: string) => new URL(u, location.href).href;

export function mediaSession(player: Player) {
	const session = typeof navigator !== 'undefined' && 'mediaSession' in navigator ? navigator.mediaSession : undefined;
	if (!session || outputPath() !== 'routed') return;

	const set = (action: MediaSessionAction, handler: MediaSessionActionHandler | null) => {
		try {
			session.setActionHandler(action, handler);
		} catch {
			// This browser doesn't offer that action.
		}
	};
	set('play', () => {
		if (player.phase === 'listening' && player.paused) void player.resume();
	});
	set('pause', () => player.pauseAll());
	set('nexttrack', () => player.skip());
	set('previoustrack', null);
	onDestroy(() => {
		for (const a of ACTIONS) set(a, null);
		try {
			session.metadata = null;
			session.playbackState = 'none';
		} catch {
			// Nothing to clear.
		}
	});

	const catalogue = sharedCatalogue();
	const theme = pageTheme();
	const artOf = (c: CallInfo, talkgroupId: number) => {
		if (c.artwork) return c.artwork;
		catalogue.need();
		return catalogue.ix ? find(catalogue.ix, { system: c.system?.id, id: talkgroupId })?.artwork : undefined;
	};

	$effect(() => {
		const c = player.replay.call ?? player.playing;
		const listening = player.phase === 'listening';
		let meta: MediaMetadataInit | null = null;
		if (c) {
			const shown = shownOf(c);
			const art = artOf(c, shown.talkgroup.id);
			const label = shown.talkgroup.label ? `TG ${shown.talkgroup.label}` : `TG ${shown.talkgroup.id}`;
			meta = {
				title: shown.talkgroup.name,
				artist: c.unit?.name ? `${label}, ${c.unit.name}` : label,
				album: 'RadioArchive',
				artwork: [art ? { src: abs(artworkURL(art, theme.dark)), sizes: '512x512' } : { src: abs(APP_ICON), sizes: '512x512', type: 'image/png' }]
			};
		} else if (listening) {
			meta = { title: 'Listening live', artist: 'RadioArchive', album: 'RadioArchive', artwork: [{ src: abs(APP_ICON), sizes: '512x512', type: 'image/png' }] };
		}
		try {
			session.metadata = meta ? new MediaMetadata(meta) : null;
			session.playbackState = player.replay.call || (listening && !player.paused) ? 'playing' : listening ? 'paused' : 'none';
		} catch {
			// Not settable here.
		}
	});
}
