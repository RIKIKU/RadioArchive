// The speaker stream in the browser (SPEC.md R138, R142; ADR 0081): the
// listening set's URL, and the one <audio> element that plays it to a
// speaker. The page never plays the stream through Web Audio: the browser
// itself sends the element to the speaker, with AirPlay in Safari and
// Cast in Chrome and Edge, so there's no third-party script.

import { encodeSet, SHARE_PARAM, type Entry } from '#lib/listening/set.ts';

/** The stream's path (internal/public/stream.go). */
export const STREAM_PATH = '/api/v1/stream.mp3';

/**
 * The longest link offered. Web servers in front of the radio (nginx by
 * default) refuse a request line over 8 KB.
 */
export const MAX_LINK = 7500;

/** The token's name in a stream link (internal/features: LinkParam). */
export const TOKEN_PARAM = 'token';

/**
 * A set's stream link: the set as a share link has it, and the token that
 * says a listener Play on a speaker is open to made it, while it's being
 * tried out (ADR 0082). '' for an empty set.
 */
export const streamLink = (set: Entry[], origin: string = location.origin, token = ''): string =>
	set.length ? `${origin}${STREAM_PATH}?${SHARE_PARAM}=${encodeSet(set)}${token ? `&${TOKEN_PARAM}=${encodeURIComponent(token)}` : ''}` : '';

/** The account's route that gives a speaker's link its token (internal/account). */
export const SPEAKER_LINK_PATH = '/api/v1/account/speaker-link';

/**
 * The token for this listener's stream links: '' while the stream is for
 * everyone and a link needs none, with when it expires otherwise; undefined
 * when the server says Play on a speaker isn't open to them (or can't be
 * reached), so the page shows nothing of it.
 */
export async function speakerToken(): Promise<{ token: string; expires?: Date } | undefined> {
	try {
		const r = await fetch(SPEAKER_LINK_PATH, { headers: { Accept: 'application/json' } });
		if (!r.ok) return undefined;
		const b = (await r.json()) as { token: string | null; expires_at?: string };
		return b.token ? { token: b.token, expires: b.expires_at ? new Date(b.expires_at) : undefined } : { token: '' };
	} catch {
		return undefined;
	}
}

/** How this browser sends an element to a speaker by itself, if it does. */
export type Sender = 'airplay' | 'cast' | undefined;

/**
 * Safari puts an AirPlay button in its own audio controls; Chrome and Edge
 * offer Cast through the Remote Playback API, which Safari has too.
 */
export function senderOf(w: object, proto: object): Sender {
	if ('WebKitPlaybackTargetAvailabilityEvent' in w || 'webkitShowPlaybackTargetPicker' in proto) return 'airplay';
	return 'remote' in proto ? 'cast' : undefined;
}

let el: HTMLAudioElement | undefined;

/**
 * The element, one for the page's life: the Listen page shows it, and it
 * plays on when the listener opens another of the radio's pages.
 */
export function speakerAudio(): HTMLAudioElement {
	if (!el) {
		el = document.createElement('audio');
		el.preload = 'none';
		el.controls = true;
		el.setAttribute('x-webkit-airplay', 'allow');
		el.setAttribute('aria-label', 'Your listening set, for a speaker');
	}
	return el;
}

/** Shows the element in host, and gives back how to take it out again: while it plays it stays on the page, out of sight. */
export function showIn(host: HTMLElement): () => void {
	const a = speakerAudio();
	a.hidden = false;
	host.append(a);
	return () => {
		if (a.paused) {
			a.remove();
			return;
		}
		// Moved in one go, so the browser doesn't pause it.
		a.hidden = true;
		document.body.append(a);
	};
}

/** Lets go of the stream, so the server stops sending it. */
export function stopStream() {
	const a = speakerAudio();
	a.pause();
	a.removeAttribute('src');
	a.load();
}

/** Why casting didn't start: the listener closed the list, or nothing was found, or anything else. */
export type CastFailure = 'cancelled' | 'none' | 'failed';

/**
 * Asks the browser for a Cast speaker and plays link on it. It must be
 * called in a press. The browser offers its speakers only for a sound it
 * has begun to read, so the stream is opened first and let go if nothing is
 * chosen.
 */
export async function cast(link: string, timeoutMs = 4000): Promise<CastFailure | undefined> {
	const a = speakerAudio();
	try {
		await new Promise<void>((resolve, reject) => {
			const late = setTimeout(() => reject(new Error('the stream did not start')), timeoutMs);
			a.addEventListener('loadedmetadata', () => (clearTimeout(late), resolve()), { once: true });
			a.addEventListener('error', () => (clearTimeout(late), reject(new Error('the stream was refused'))), { once: true });
			a.preload = 'metadata';
			a.src = link;
			a.load();
		});
		await a.remote.prompt();
		await a.play();
		return undefined;
	} catch (err) {
		stopStream();
		const name = err instanceof DOMException ? err.name : '';
		if (name === 'NotAllowedError' || name === 'AbortError') return 'cancelled';
		return name === 'NotFoundError' ? 'none' : 'failed';
	} finally {
		a.preload = 'none';
	}
}
