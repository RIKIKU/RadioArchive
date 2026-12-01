// The listener's listening set (SPEC.md R41, R43; ADR 0008), with its
// priority marks, kept in localStorage, so it's there next time, and saved
// to the account too when signed in (ADR 0009). A fireground link (R101) or
// an in-progress call link (R61) adds its talkgroups to it, as any other
// change does (ADR 0059); a fireground link marks them priority too (ADR 0068).
//
// Hold (R44) is the player's and is never kept here.
import { entryOf, formatKept, keyOf, parseKept, resolve, type Entry, type Index, type Talkgroup } from './set.ts';

const SAVED = 'radioarchive.listening-set';

function read(key: string): Entry[] {
	try {
		return parseKept(localStorage.getItem(key));
	} catch {
		// Storage switched off: the set lives as long as the page.
		return [];
	}
}

function write(key: string, entries: Entry[]) {
	try {
		if (entries.length) localStorage.setItem(key, formatKept(entries));
		else localStorage.removeItem(key);
	} catch {
		// As above.
	}
}

/** A talkgroup Avoid turned off (ADR 0055): its entry, priority mark and all. */
export interface Avoided {
	entry: Entry;
}

export class ListeningState {
	/** The listening set, as saved. */
	saved: Entry[] = $state(read(SAVED));

	/** Told whenever the saved set changes: the account saves it too, when
	 * signed in (ADR 0009). */
	onsetchange: (() => void) | undefined;

	/** What links added on this page (ADR 0059), for the account's set to
	 * take back in if it takes the browser's place. */
	#fromLinks: { talkgroup: Talkgroup; priority: boolean }[] = [];

	#saveSet() {
		write(SAVED, this.saved);
		this.onsetchange?.();
	}

	/**
	 * Rewrites what's kept under each talkgroup's key as the catalogue has it
	 * now (a deployment that gained or lost a system), so a talkgroup is
	 * found by its key alone. What isn't public now is kept as it is: it may
	 * be public again later, and it's never shown or sent meanwhile.
	 */
	settle(ix: Index) {
		const out: Entry[] = [];
		const seen = new Set<string>();
		for (const e of this.saved) {
			const r = resolve(ix, [e])[0];
			const next = r ? entryOf(r.talkgroup, !!e.priority) : e;
			if (seen.has(keyOf(next))) continue;
			seen.add(keyOf(next));
			out.push(next);
		}
		if (JSON.stringify(out) !== JSON.stringify(this.saved)) {
			this.saved = out;
			this.#saveSet();
		}
	}

	/** Whether a talkgroup is in the saved set. */
	inSet(t: Talkgroup): boolean {
		return this.saved.some((e) => keyOf(e) === keyOf(t));
	}

	/** Whether a talkgroup in the set is marked priority. */
	isPriority(t: Talkgroup): boolean {
		return this.saved.some((e) => keyOf(e) === keyOf(t) && e.priority);
	}

	/** Puts talkgroups in the set as they are now (a group's, R42), keeping
	 * any already there. */
	add(...ts: Talkgroup[]) {
		// By key, so switching on a whole system's talkgroups at once
		// (All on) stays quick.
		const have = new Set(this.saved.map(keyOf));
		const fresh: Talkgroup[] = [];
		for (const t of ts) {
			const k = keyOf(t);
			if (have.has(k)) continue;
			have.add(k);
			fresh.push(t);
		}
		if (fresh.length) {
			this.saved = [...this.saved, ...fresh.map((t) => entryOf(t))];
			this.#saveSet();
		}
	}

	/** Takes talkgroups out of the set. */
	remove(...ts: Talkgroup[]) {
		const keys = new Set(ts.map(keyOf));
		if (!this.saved.some((e) => keys.has(keyOf(e)))) return;
		this.saved = this.saved.filter((e) => !keys.has(keyOf(e)));
		this.#saveSet();
	}

	/** Marks a talkgroup in the set priority, or takes the mark off (R43). */
	setPriority(t: Talkgroup, priority: boolean) {
		this.saved = this.saved.map((e) => (keyOf(e) === keyOf(t) ? (priority ? { ...e, priority: true } : { system: e.system, id: e.id }) : e));
		this.#saveSet();
	}

	/** Flips a talkgroup's priority mark (a chip's long press or star). One
	 * not in the set joins it, marked priority. */
	togglePriority(t: Talkgroup) {
		if (!this.inSet(t)) {
			this.add(t);
			this.setPriority(t, true);
			return;
		}
		this.setPriority(t, !this.isPriority(t));
	}

	/**
	 * Adds a link's talkgroup to the set (a fireground link, R101, or an
	 * in-progress call link, R61; ADR 0059). Without `priority` (a call
	 * link), one already in the set is left as it is, priority mark and all.
	 * With `priority` (a fireground link, ADR 0068), the talkgroup is marked
	 * priority too, whether it was in the set or not. Says what happened:
	 * added; already in the set (with `priority`, already marked); or in the
	 * set and now marked priority.
	 */
	addFromLink(t: Talkgroup): 'in-set' | 'added';
	addFromLink(t: Talkgroup, opts: { priority: true }): 'in-set' | 'added' | 'marked';
	addFromLink(t: Talkgroup, opts: { priority?: boolean } = {}): 'in-set' | 'added' | 'marked' {
		const priority = !!opts.priority;
		const was = this.inSet(t);
		if (was && (!priority || this.isPriority(t))) {
			// Kept, so the account's set taking the browser's place keeps the mark.
			if (priority) this.#fromLinks.push({ talkgroup: t, priority });
			return 'in-set';
		}
		this.#fromLinks.push({ talkgroup: t, priority });
		if (was) {
			this.setPriority(t, true);
			return 'marked';
		}
		this.saved = [...this.saved, entryOf(t, priority)];
		this.#saveSet();
		return 'added';
	}

	/**
	 * The account's set has just taken the browser's place (ADR 0009): what
	 * links added on this page joins it again, so a link opened while the
	 * account was being read isn't lost, and a fireground link's priority
	 * mark with it (ADR 0068). Says whether anything changed.
	 */
	keepLinks(): boolean {
		// Each talkgroup once, marked if any link marked it.
		const want = new Map<string, Entry>();
		for (const { talkgroup, priority } of this.#fromLinks) {
			const k = keyOf(talkgroup);
			want.set(k, entryOf(talkgroup, priority || !!want.get(k)?.priority));
		}
		let changed = false;
		const next = this.saved.map((e) => {
			const k = keyOf(e);
			const w = want.get(k);
			want.delete(k);
			if (!w?.priority || e.priority) return e;
			changed = true;
			return { system: e.system, id: e.id, priority: true };
		});
		if (!changed && !want.size) return false;
		this.saved = [...next, ...want.values()];
		this.#saveSet();
		return true;
	}

	/**
	 * Turns one talkgroup off (Avoid, ADR 0055): out of the set, as a chip's
	 * tap does. Says what it was, priority mark and all, for Undo; undefined
	 * if it wasn't in the set (a call heard only through a patch).
	 */
	turnOff(t: { system?: number; id: number }): Avoided | undefined {
		const k = keyOf(t);
		const entry = this.saved.find((e) => keyOf(e) === k);
		if (!entry) return undefined;
		this.saved = this.saved.filter((e) => keyOf(e) !== k);
		this.#saveSet();
		return { entry };
	}

	/** Undo of turnOff: the talkgroup is back in the set, with its priority mark. */
	turnBackOn(a: Avoided) {
		const k = keyOf(a.entry);
		if (this.saved.some((e) => keyOf(e) === k)) return;
		this.saved = [...this.saved, a.entry];
		this.#saveSet();
	}

	/** Replaces the set with another (a share link's, R41, or the account's). */
	replace(entries: Entry[]) {
		this.saved = entries.map((e) => (e.priority ? { system: e.system, id: e.id, priority: true } : { system: e.system, id: e.id }));
		this.#saveSet();
	}
}

let shared: ListeningState | undefined;

/** The page's one listening state, shared by the Listen page and the
 * account (the frame's account menu). */
export function listeningState(): ListeningState {
	shared ??= new ListeningState();
	return shared;
}
