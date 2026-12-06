// The listener's live feed (SPEC.md R36, R37; ADR 0007): one WebSocket to
// /api/v1/live. It sends the listening set as a `set` message, again
// whenever the set changes, keeps the highest event ID it has seen, and
// after a dropped connection opens a new one and resumes from that ID.
// Message types it doesn't know are ignored.
//
// A socket can die without a close: a network change behind a locked phone,
// or a proxy dropping it. The server sends a ping message at least every
// ping_ms (its welcome says how often), so a socket that has heard nothing
// for SILENCE_FACTOR times that is closed here and a new one opened, as
// after a drop. The browser's online event, and the page becoming visible,
// check at once, since a timer may not have run meanwhile (ADR 0074).

import type { LiveTalkgroup } from './listening-set.ts';
import type { LedLooks } from '../led.ts';
import type { Artwork } from '../listening/set.ts';
import { limitOf } from '../limits.ts';

export const LIVE_PATH = '/api/v1/live';

/** A talkgroup as call events carry it (ADR 0007). */
export interface EventTalkgroup {
	id: number;
	label: string;
	name: string;
	tag?: string;
	groups?: string[];
	led_colour?: string | null;
	/** led_colour as each look and theme draws it (ADR 0062). */
	led?: LedLooks | null;
	alert?: string | null;
}

/** A call event: call_start, transmission, call_end, call_delayed (ADR 0007). */
export interface CallEvent {
	type: 'call_start' | 'transmission' | 'call_end' | 'call_delayed';
	event_id: number;
	call_id: string;
	talkgroup: EventTalkgroup;
	patched_talkgroups?: number[];
	unit: { id: number; name: string } | null;
	started_at: string;
	system?: { id: number; label: string; name: string };
	offset_ms?: number;
	ended_at?: string;
	duration_ms?: number;
	delay_minutes?: number;
	recording?: { url: string; type: string; size: number };
	/** The call's own picture, a patch's map (ADR 0063); absent for most calls. */
	artwork?: Artwork;
}

export interface FeedHandlers {
	/** A call event, in the order the server sent it. */
	event(e: CallEvent): void;
	/** A call has been withdrawn (R31): end it, playing or queued, and forget it. */
	withdrawn(callId: string): void;
	/** One Opus frame of a live call. */
	frame(callId: string, seq: number, packet: Uint8Array): void;
	/** The socket is open and the set taken, or not. */
	connected?(on: boolean): void;
	/**
	 * A feed notice is on or off (R15, R71; ADR 0007, 0010, 0037). A new
	 * socket starts with every notice off: each welcome calls this with
	 * every kind the listener has been told is on, off. A refused socket's
	 * notice comes with the server's message (ADR 0039).
	 */
	notice?(kind: NoticeKind, active: boolean, message?: string): void;
	/**
	 * The server has said the notice is off (ADR 0050): it sent the
	 * notice's off, or took the set (listening) without having sent the
	 * notice's on since the welcome, which it would have sent first. A
	 * welcome's own reset of the notices is not this: it says nothing of
	 * the outage, only that the socket is new.
	 */
	noticeOff?(kind: NoticeKind): void;
}

/**
 * The feed notices (ADR 0007): the recorder notice (R15), which the server
 * sends, and a socket refused over a limit (R71, ADR 0037), which the feed
 * raises itself (ADR 0039): "the radio is full", or too many from here.
 */
export type NoticeKind = 'recorders' | 'radio_full' | 'too_many_live';
const NOTICES: readonly NoticeKind[] = ['recorders', 'radio_full', 'too_many_live'];

/** The binary frame's header (ADR 0007): kind, reserved, call ID, frame number. */
export const FRAME_HEADER = 24;
const KIND_OPUS = 0x01;

const hex = (b: Uint8Array) => Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');

/** Reads one binary frame: its call's ID in text form, its number and its packet. */
export function readFrame(buf: ArrayBuffer): { callId: string; seq: number; packet: Uint8Array } | undefined {
	if (buf.byteLength <= FRAME_HEADER) return undefined;
	const b = new Uint8Array(buf);
	if (b[0] !== KIND_OPUS) return undefined;
	const h = hex(b.subarray(4, 20));
	const callId = `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
	const seq = new DataView(buf).getUint32(20, true);
	return { callId, seq, packet: b.subarray(FRAME_HEADER) };
}

/** How long to wait before the n-th reconnect in a row: 0.5 s doubling to 10 s, with jitter. */
const backoff = (n: number) => Math.min(10_000, 500 * 2 ** n) * (0.75 + Math.random() / 2);

/**
 * How many ping intervals of silence close a socket (ADR 0074): one and a
 * half, so one late ping never does, and a dead socket is found within
 * about 45 s at the server's 30 s.
 */
export const SILENCE_FACTOR = 1.5;
/**
 * The server's ping interval until its welcome says (ADR 0007, 0074): its
 * default, LIVE_PING's. A socket that never sends a welcome is closed after
 * the silence this makes.
 */
const DEFAULT_PING_MS = 30_000;

export class LiveFeed {
	#h: FeedHandlers;
	#url: string;
	#ws: WebSocket | undefined;
	#set: LiveTalkgroup[] = [];
	#lastEventId: number | undefined;
	#welcomed = false;
	/** The notices the server has sent on since this socket's welcome. */
	#on = new Set<NoticeKind>();
	#stopped = true;
	#tries = 0;
	#timer: ReturnType<typeof setTimeout> | undefined;
	/** The retry waits as a refusal over a limit said (ADR 0039): nothing hurries it. */
	#refused = false;
	/** When this socket last heard anything, by the wall clock, which runs on while a phone sleeps. */
	#heard = 0;
	/** How long this socket may be silent: SILENCE_FACTOR times the server's ping interval. */
	#silence = DEFAULT_PING_MS * SILENCE_FACTOR;
	#watch: ReturnType<typeof setTimeout> | undefined;

	constructor(h: FeedHandlers, url?: string) {
		this.#h = h;
		this.#url = url ?? `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}${LIVE_PATH}`;
	}

	/** The highest event ID seen, which a reconnect resumes from. */
	get lastEventId(): number | undefined {
		return this.#lastEventId;
	}

	/** Opens the feed, hearing set. */
	start(set: LiveTalkgroup[]) {
		this.#set = set;
		if (!this.#stopped) return;
		this.#stopped = false;
		addEventListener('online', this.#wake);
		document.addEventListener('visibilitychange', this.#wake);
		this.#connect();
	}

	/** Changes what the feed hears: sent at once when the socket is open. */
	setTalkgroups(set: LiveTalkgroup[]) {
		this.#set = set;
		if (this.#welcomed) this.#sendSet();
	}

	/** Closes the feed for good. */
	stop() {
		this.#stopped = true;
		clearTimeout(this.#timer);
		this.#unwatch();
		removeEventListener('online', this.#wake);
		document.removeEventListener('visibilitychange', this.#wake);
		const ws = this.#ws;
		this.#ws = undefined;
		this.#welcomed = false;
		ws?.close(1000);
		for (const k of NOTICES) if (k !== 'recorders') this.#h.notice?.(k, false);
	}

	#connect() {
		let ws: WebSocket;
		try {
			ws = new WebSocket(this.#url);
		} catch {
			// Refused before it was tried (a URL the page's CSP or the
			// browser's blocked ports refuse): a failed try like any other.
			this.#retry(backoff(this.#tries++));
			return;
		}
		ws.binaryType = 'arraybuffer';
		this.#ws = ws;
		this.#silence = DEFAULT_PING_MS * SILENCE_FACTOR;
		this.#hear();
		let opened = false;
		ws.onopen = () => {
			opened = true;
			if (this.#ws === ws) this.#hear();
		};
		ws.onmessage = (m) => {
			if (this.#ws !== ws) return;
			this.#hear();
			if (m.data instanceof ArrayBuffer) {
				const f = readFrame(m.data);
				if (f) this.#h.frame(f.callId, f.seq, f.packet);
				return;
			}
			this.#text(String(m.data));
		};
		ws.onclose = () => {
			if (this.#ws !== ws) return;
			this.#ws = undefined;
			this.#welcomed = false;
			this.#unwatch();
			this.#h.connected?.(false);
			if (this.#stopped) return;
			if (opened) {
				this.#retry(backoff(this.#tries++));
				return;
			}
			// Closed before it opened: maybe refused over a limit, which a
			// WebSocket can't say, so the feed asks (ADR 0037, 0039).
			void this.#refusal().then((l) => {
				if (this.#stopped || this.#ws) return;
				if (!l) {
					this.#retry(backoff(this.#tries++));
					return;
				}
				const kind: NoticeKind = l.error === 'radio_full' ? 'radio_full' : 'too_many_live';
				this.#h.notice?.(kind === 'radio_full' ? 'too_many_live' : 'radio_full', false);
				this.#h.notice?.(kind, true, l.message);
				this.#retry(l.retry_after * 1000, true);
			});
		};
	}

	#retry(ms: number, refused = false) {
		clearTimeout(this.#timer);
		this.#refused = refused;
		this.#timer = setTimeout(() => {
			this.#timer = undefined;
			if (!this.#stopped) this.#connect();
		}, ms);
	}

	/** The socket heard something: its silence starts again. */
	#hear() {
		this.#heard = Date.now();
		if (this.#watch === undefined) this.#arm();
	}

	/** Checks the socket's silence when it would run out. */
	#arm() {
		clearTimeout(this.#watch);
		this.#watch = setTimeout(
			() => {
				this.#watch = undefined;
				if (this.#stopped || !this.#ws) return;
				if (this.#silent()) this.#drop(backoff(this.#tries++));
				else this.#arm();
			},
			Math.max(0, this.#heard + this.#silence - Date.now())
		);
	}

	#unwatch() {
		clearTimeout(this.#watch);
		this.#watch = undefined;
	}

	#silent() {
		return Date.now() - this.#heard >= this.#silence;
	}

	/**
	 * Gives up on a socket gone silent: closes it, says the feed isn't
	 * connected, and opens another after ms, as after a drop (ADR 0074). Its
	 * close may never come, so nothing waits for it.
	 */
	#drop(ms: number) {
		const ws = this.#ws;
		this.#ws = undefined;
		this.#welcomed = false;
		this.#unwatch();
		this.#h.connected?.(false);
		try {
			ws?.close(4000, 'silent');
		} catch {
			// Already closing.
		}
		this.#retry(ms);
	}

	/**
	 * Back online, or the page visible again: a socket silent past its time
	 * is dropped at once, and a retry waiting out its backoff goes now. One
	 * waiting as a refusal said still waits (ADR 0074).
	 */
	#wake = () => {
		if (this.#stopped || document.visibilityState === 'hidden') return;
		if (this.#ws) {
			if (this.#silent()) this.#drop(0);
			return;
		}
		if (this.#timer !== undefined && !this.#refused) this.#retry(0);
	};

	/** Why the last socket was refused, if over a limit: the live path asked by a plain GET (ADR 0037). */
	async #refusal() {
		try {
			const r = await fetch(this.#url.replace(/^ws/, 'http'), { headers: { Accept: 'application/json' } });
			return await limitOf(r);
		} catch {
			return undefined;
		}
	}

	#text(text: string) {
		let m: { type?: unknown; event_id?: unknown; last_event_id?: unknown; ping_ms?: unknown; call_id?: unknown; notice?: unknown; active?: unknown };
		try {
			m = JSON.parse(text);
		} catch {
			return;
		}
		if (typeof m.event_id === 'number' && (this.#lastEventId === undefined || m.event_id > this.#lastEventId)) this.#lastEventId = m.event_id;
		switch (m.type) {
			case 'welcome':
				// The first socket resumes from the latest event when it opened,
				// so the first event it could miss is the next one.
				if (this.#lastEventId === undefined && typeof m.last_event_id === 'number') this.#lastEventId = m.last_event_id;
				// How often the server pings this socket (ADR 0074): its silence
				// is timed by that from now on.
				if (typeof m.ping_ms === 'number' && m.ping_ms > 0) {
					this.#silence = m.ping_ms * SILENCE_FACTOR;
					this.#arm();
				}
				this.#welcomed = true;
				// A new socket starts with every notice off; one that's on comes next.
				for (const k of NOTICES) this.#h.notice?.(k, false);
				this.#on.clear();
				this.#sendSet(true);
				return;
			case 'listening':
				this.#tries = 0;
				this.#h.connected?.(true);
				// A notice that's on comes before the listening (ADR 0010), so
				// one not on by now is off.
				for (const k of NOTICES) if (!this.#on.has(k)) this.#h.noticeOff?.(k);
				return;
			case 'ping':
				// Heard, which is all it's for.
				return;
			case 'call_start':
			case 'transmission':
			case 'call_end':
			case 'call_delayed':
				if (typeof m.call_id === 'string') this.#h.event(m as CallEvent);
				return;
			case 'call_withdrawn':
				if (typeof m.call_id === 'string') this.#h.withdrawn(m.call_id);
				return;
			case 'notice':
				if (NOTICES.includes(m.notice as NoticeKind) && typeof m.active === 'boolean') {
					const kind = m.notice as NoticeKind;
					this.#h.notice?.(kind, m.active);
					if (m.active) this.#on.add(kind);
					else {
						this.#on.delete(kind);
						this.#h.noticeOff?.(kind);
					}
				}
				return;
		}
	}

	#sendSet(first = false) {
		const msg: { type: 'set'; talkgroups: LiveTalkgroup[]; last_event_id?: number } = { type: 'set', talkgroups: this.#set };
		// last_event_id is read only in a socket's first set.
		if (first && this.#lastEventId !== undefined) msg.last_event_id = this.#lastEventId;
		try {
			this.#ws?.send(JSON.stringify(msg));
		} catch {
			// Closing: the reconnect sends it.
		}
	}
}
