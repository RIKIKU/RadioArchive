// Resume listening (SPEC.md R127; ADR 0071). iOS may close the home-screen
// app (or a Safari tab) while it plays in the background, and won't let a
// page start sound again without a tap. So, on an iPhone or iPad, while
// live listening is on the page notes the time in localStorage, every
// minute and as the page is hidden; Stop listening clears it. When the page
// opens with a note less than RESUME_WITHIN_MS old, the dock's Start
// listening reads Resume listening: one tap starts live again. Elsewhere
// nothing is kept and nothing changes.
//
// Every access to localStorage is wrapped: storage that's off only means
// no Resume listening.

export const WAS_LISTENING_KEY = 'radioarchive.was-listening';
/** How long after the page went away Resume listening is offered: overnight, not a week later. */
export const RESUME_WITHIN_MS = 12 * 60 * 60_000;

/** Whether a note (as kept) says the page was listening within RESUME_WITHIN_MS of now. */
export function wasListening(kept: string | null, now: number): boolean {
	try {
		const n = JSON.parse(kept ?? 'null') as { v?: unknown; at?: unknown } | null;
		if (n?.v !== 1 || typeof n.at !== 'number') return false;
		return n.at <= now + 60_000 && now - n.at < RESUME_WITHIN_MS;
	} catch {
		return false;
	}
}

function read(): string | null {
	try {
		return localStorage.getItem(WAS_LISTENING_KEY);
	} catch {
		return null;
	}
}

export class ResumeListening {
	/** The page opened after live listening went away unasked: the dock offers Resume listening. */
	offered = $state(false);
	readonly #on: boolean;

	/** on: whether this browser keeps the note (an iPhone or iPad). */
	constructor(on: boolean, now = Date.now()) {
		this.#on = on;
		this.offered = on && wasListening(read(), now);
	}

	/** Live listening is on: notes the time. */
	listening(now = Date.now()) {
		this.offered = false;
		if (!this.#on) return;
		try {
			localStorage.setItem(WAS_LISTENING_KEY, JSON.stringify({ v: 1, at: now }));
		} catch {
			// Storage switched off: no Resume listening.
		}
	}

	/** The listener stopped listening: nothing to resume. */
	stopped() {
		this.offered = false;
		if (!this.#on) return;
		try {
			localStorage.removeItem(WAS_LISTENING_KEY);
		} catch {
			// Nothing kept.
		}
	}
}
