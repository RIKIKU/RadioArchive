// Where the players' Web Audio goes (SPEC.md R127; ADR 0071): straight to
// the speakers (ctx.destination), as it always has, or carried by an
// <audio> element. iOS suspends Web Audio played straight to the speakers
// as soon as the page goes to the background, and treats it as media
// playback (background, lock screen, Control Centre) once an element plays
// it: the graph ends in a MediaStream (createMediaStreamDestination), the
// element's srcObject, and the element plays.
//
// Which path is the browser's (outputPath): carried on an iPhone or iPad
// only. Measured in Chromium, Firefox and WebKit (ADR 0071), the carried
// path is never better elsewhere: later to start and to sound, a stall as
// it starts, and in Playwright's WebKit no sound at all. The owner's
// condition is that desktops and Android stay as they are, so they keep
// the direct path. The `radioarchive.audio-path` key in
// localStorage, `routed` or `direct`, overrides it, to try either path on
// any browser.
//
// An Output is made inside the press that made its context (the element's
// play() needs the gesture). If the element's play() is refused, or the
// browser has no createMediaStreamDestination, it goes straight to the
// speakers instead, as before. The live player and a replay each have one
// (player.svelte.ts, replay.svelte.ts). Pausing pauses the element as
// well as suspending the context: with only the context suspended, iOS
// plays the element's last buffered audio over and over (#201).
//
// It announces on the window, for the browser tests:
//
//   radioarchive:output  {player, wanted, path, reason?}   made (path is what plays now), or fallen back (reason)

import { appleMobile, whereNow, type Where } from '#lib/homescreen/platform.ts';

export type OutputPath = 'direct' | 'routed';

/** The key that overrides the browser's path, `routed` or `direct`. */
export const AUDIO_PATH_KEY = 'radioarchive.audio-path';

function overridden(): OutputPath | undefined {
	try {
		const v = localStorage.getItem(AUDIO_PATH_KEY);
		return v === 'routed' || v === 'direct' ? v : undefined;
	} catch {
		return undefined;
	}
}

/** The path this browser's players take: carried by an element on an iPhone or iPad, else straight to the speakers. */
export function outputPath(w: Where = whereNow(), override: OutputPath | undefined = overridden()): OutputPath {
	return override ?? (appleMobile(w) ? 'routed' : 'direct');
}

function announce(detail: object) {
	window.dispatchEvent(new CustomEvent('radioarchive:output', { detail }));
}

export class Output {
	/** What the player's graph connects to, in place of ctx.destination. */
	readonly node: GainNode;
	/** What plays now: routed until a refusal sends it straight to the speakers. */
	path: OutputPath = 'direct';
	/** The element carrying it, while routed. */
	el: HTMLAudioElement | undefined;
	readonly #ctx: AudioContext;
	readonly #player: string;
	#closed = false;

	/** Call it inside the press that made ctx, before any await. player names it in the announcement. */
	constructor(ctx: AudioContext, player: 'live' | 'replay', wanted: OutputPath = outputPath()) {
		this.#ctx = ctx;
		this.#player = player;
		this.node = ctx.createGain();
		if (wanted === 'routed' && typeof ctx.createMediaStreamDestination === 'function') {
			try {
				const dest = ctx.createMediaStreamDestination();
				const el = document.createElement('audio');
				el.dataset.radioarchiveOutput = player;
				el.setAttribute('aria-hidden', 'true');
				el.srcObject = dest.stream;
				document.body.append(el);
				this.node.connect(dest);
				this.el = el;
				this.path = 'routed';
			} catch {
				this.el?.remove();
				this.el = undefined;
			}
		}
		if (this.path === 'direct') this.node.connect(ctx.destination);
		announce({ player, wanted, path: this.path, ...(wanted === 'routed' && this.path === 'direct' ? { reason: 'unsupported' } : {}) });
		this.play();
	}

	/** Plays the element (on start and resume). A refusal sends the audio straight to the speakers. */
	play() {
		const el = this.el;
		if (!el || this.#closed || !el.paused) return;
		let p: Promise<void> | undefined;
		try {
			p = el.play();
		} catch {
			this.#fallBack('refused');
			return;
		}
		p?.catch((e: unknown) => {
			// A pause() before it started isn't a refusal.
			if ((e as { name?: string })?.name === 'AbortError') return;
			this.#fallBack('refused');
		});
	}

	/** Pauses the element, so iOS doesn't repeat its last buffered audio while the context is suspended. */
	pause() {
		this.el?.pause();
	}

	/** The context is closing: the element goes with it. */
	close() {
		this.#closed = true;
		this.#drop();
	}

	#fallBack(reason: string) {
		if (this.#closed || this.path === 'direct') return;
		this.path = 'direct';
		this.#drop();
		try {
			this.node.disconnect();
			this.node.connect(this.#ctx.destination);
		} catch {
			// The context has closed.
		}
		announce({ player: this.#player, wanted: 'routed', path: 'direct', reason });
	}

	#drop() {
		const el = this.el;
		this.el = undefined;
		if (!el) return;
		el.pause();
		el.srcObject = null;
		el.remove();
	}
}
