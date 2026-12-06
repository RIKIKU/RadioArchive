// The listening set (SPEC.md R41, R42, R43; ADR 0008): the talkgroups
// a listener hears, as the browser keeps them, and the share link that
// carries them to another browser. Nothing here touches the page or the
// network, so it can be tested on its own (tests/share-link.spec.ts).

import type { LedLooks } from '#lib/led.ts';

/** A system, in the catalogue only when there are several (R15). */
export interface System {
	id: number;
	label: string;
	name: string;
}

/** A public talkgroup as the catalogue gives it (ADR 0006). */
export interface Talkgroup {
	/** Its system's ID, only when there are several systems. */
	system?: number;
	id: number;
	label: string;
	/** What's shown (R24, R130): the name, else the label, else the ID, with a fireground channel number the name lacks ("FGD 540"). */
	name: string;
	tag: string;
	groups: string[];
	led_colour: string | null;
	/** led_colour as each look and theme draws it (ADR 0062); the server's, null for none. */
	led?: LedLooks | null;
	alert: string | null;
	delay_minutes: number;
	fireground_channel: number | null;
	/**
	 * Not heard in the quiet window while its system was receiving (R114;
	 * ADR 0054): listeners' lists leave it out, and its first call brings
	 * it back. A listening set naming it keeps it, and hears it live.
	 */
	quiet?: boolean;
	/** Whole days it hasn't been heard, when it's quiet. */
	not_heard_days?: number;
	/** Its call picture (R118-R121; ADR 0061). */
	artwork?: Artwork;
}

/**
 * A talkgroup's picture: a square PNG or JPEG at a URL versioned by its
 * content (cached for good), in the light theme and the dark (the same
 * URL for an uploaded picture). alt is what it shows in words, "" when the
 * talkgroup's name beside it says it; credit is a region map's data
 * credit, shown where the picture is (R121).
 */
export interface Artwork {
	url: string;
	dark_url: string;
	alt: string;
	credit: string | null;
}

/** GET /api/v1/catalogue: every public talkgroup, in the catalogue's order. */
export interface Catalogue {
	systems?: System[];
	tags: string[];
	groups: string[];
	talkgroups: Talkgroup[];
	/** The quiet window, in days (R114). */
	quiet_window_days?: number;
	/** The retention period, in days (R88; issue #203); left out when the server doesn't know it. */
	retention_days?: number;
}

/**
 * One talkgroup in a set, as the browser keeps it: its ID, its system's ID
 * only when the deployment has several, and its priority mark (R43).
 */
export interface Entry {
	system?: number;
	id: number;
	priority?: boolean;
}

/** A talkgroup's key: "1001", or "2.1001" when there are several systems. */
export const keyOf = (t: { system?: number; id: number }): string => (t.system === undefined ? String(t.id) : `${t.system}.${t.id}`);

/** The catalogue, looked up by key and by ID. */
export interface Index {
	catalogue: Catalogue;
	byKey: Map<string, Talkgroup>;
	/** The first talkgroup in the catalogue's order with each ID. */
	byId: Map<number, Talkgroup>;
	/** Whether the deployment shows one system (the catalogue names none). */
	single: boolean;
	/** The talkgroups that aren't quiet, in the catalogue's order: what the lists show (R114). */
	shown: Talkgroup[];
	/** How many are quiet. */
	quiet: number;
}

export function indexOf(catalogue: Catalogue): Index {
	const byKey = new Map<string, Talkgroup>();
	const byId = new Map<number, Talkgroup>();
	const shown: Talkgroup[] = [];
	for (const t of catalogue.talkgroups) {
		byKey.set(keyOf(t), t);
		if (!byId.has(t.id)) byId.set(t.id, t);
		if (!t.quiet) shown.push(t);
	}
	return { catalogue, byKey, byId, single: !catalogue.systems?.length, shown, quiet: catalogue.talkgroups.length - shown.length };
}

/** What a quiet talkgroup's chip or option says of it. */
export const quietNote = (t: Talkgroup): string | undefined => {
	if (!t.quiet) return undefined;
	const n = t.not_heard_days ?? 0;
	return `Not heard in ${n} day${n === 1 ? '' : 's'}`;
};

/**
 * A copy of the index with a talkgroup no longer quiet: a live call on it
 * brings it back at once (R117), before the next catalogue read says so.
 * The same index when it isn't quiet.
 */
export function heard(ix: Index, key: string): Index {
	const t = ix.byKey.get(key);
	if (!t?.quiet) return ix;
	return indexOf({ ...ix.catalogue, talkgroups: ix.catalogue.talkgroups.map((x) => (x === t ? { ...x, quiet: false, not_heard_days: undefined } : x)) });
}

/**
 * The public talkgroup an entry names, or none. An entry kept while there
 * was one system has no system, and names the first talkgroup with its ID
 * once there are several; one kept while there were several names its own,
 * or, once there's one system again, the talkgroup with its ID.
 */
export function find(ix: Index, e: { system?: number; id: number }): Talkgroup | undefined {
	if (e.system === undefined) return ix.byId.get(e.id);
	return ix.byKey.get(keyOf(e)) ?? (ix.single ? ix.byId.get(e.id) : undefined);
}

/** An entry for a catalogue talkgroup. */
export const entryOf = (t: Talkgroup, priority = false): Entry => (priority ? { system: t.system, id: t.id, priority } : { system: t.system, id: t.id });

/**
 * The entries as the catalogue's talkgroups now: each entry once, in its
 * order, under its talkgroup's own key, and only those still public. What
 * isn't public any more is left out without a word (R33).
 */
export function resolve(ix: Index, entries: Entry[]): { talkgroup: Talkgroup; priority: boolean }[] {
	const seen = new Set<string>();
	const out: { talkgroup: Talkgroup; priority: boolean }[] = [];
	for (const e of entries) {
		const t = find(ix, e);
		if (!t || seen.has(keyOf(t))) continue;
		seen.add(keyOf(t));
		out.push({ talkgroup: t, priority: !!e.priority });
	}
	return out;
}

/** Whether a value is an entry the browser could have kept. */
function isEntry(v: unknown): v is Entry {
	if (!v || typeof v !== 'object') return false;
	const e = v as Record<string, unknown>;
	return (
		Number.isSafeInteger(e.id) &&
		(e.id as number) > 0 &&
		(e.system === undefined || (Number.isSafeInteger(e.system) && (e.system as number) > 0)) &&
		(e.priority === undefined || typeof e.priority === 'boolean')
	);
}

/** Entries kept as JSON ({"v":1,"talkgroups":[…]}); anything else is none. */
export function parseKept(text: string | null): Entry[] {
	if (!text) return [];
	try {
		const kept = JSON.parse(text);
		if (kept?.v !== 1 || !Array.isArray(kept.talkgroups)) return [];
		return kept.talkgroups.filter(isEntry).map((e: Entry) => (e.priority ? { system: e.system, id: e.id, priority: true } : { system: e.system, id: e.id }));
	} catch {
		return [];
	}
}

/** Entries as the browser keeps them. */
export const formatKept = (entries: Entry[]): string => JSON.stringify({ v: 1, talkgroups: entries });

// The share link (R41; ADR 0008): /?set=1001,1002p,1010-1015,2.1001
//
//   set   := item ("," item)*
//   item  := [system "."] id ["-" id] ["p"]
//
// Decimal talkgroup IDs; a run of three or more consecutive IDs with the
// same system and mark is written as a range; "p" marks priority; the
// system is written only when the deployment has several.

/** The share link's query parameter. */
export const SHARE_PARAM = 'set';

/** The most items a share link is read for; the rest are left out. */
export const MAX_ITEMS = 5000;

/** The set in a share link's form. */
export function encodeSet(entries: Entry[]): string {
	const sorted = [...entries].sort((a, b) => (a.system ?? 0) - (b.system ?? 0) || a.id - b.id);
	const items: string[] = [];
	for (let i = 0; i < sorted.length; ) {
		let j = i;
		const same = (x: Entry, y: Entry) => x.system === y.system && !!x.priority === !!y.priority;
		while (j + 1 < sorted.length && same(sorted[j + 1], sorted[i]) && sorted[j + 1].id === sorted[j].id + 1) j++;
		const e = sorted[i];
		const at = e.system === undefined ? '' : `${e.system}.`;
		const mark = e.priority ? 'p' : '';
		if (j - i >= 2) {
			items.push(`${at}${e.id}-${sorted[j].id}${mark}`);
			i = j + 1;
		} else {
			items.push(`${at}${e.id}${mark}`);
			i++;
		}
	}
	return items.join(',');
}

/** One item of a share link: a talkgroup ID or a range of them. */
export interface Span {
	system?: number;
	from: number;
	to: number;
	priority: boolean;
}

const item = /^(?:(\d{1,10})\.)?(\d{1,10})(?:-(\d{1,10}))?(p?)$/;
const MAX_ID = 2 ** 31 - 1;

/** A share link's set, as written; an item that isn't one is left out. */
export function decodeSet(text: string): Span[] {
	const out: Span[] = [];
	for (const part of text.split(',').slice(0, MAX_ITEMS)) {
		const m = item.exec(part.trim());
		if (!m) continue;
		const system = m[1] === undefined ? undefined : Number(m[1]);
		const from = Number(m[2]);
		const to = m[3] === undefined ? from : Number(m[3]);
		if (from < 1 || to < from || to > MAX_ID || (system !== undefined && (system < 1 || system > Number.MAX_SAFE_INTEGER))) continue;
		out.push({ system, from, to, priority: m[4] === 'p' });
	}
	return out;
}

/**
 * The public talkgroups a share link names, in the catalogue's order, each
 * marked priority if any item naming it is. A talkgroup that isn't public
 * isn't in the catalogue, so it's dropped silently (R33): a link naming a
 * hidden talkgroup reads exactly as one naming a talkgroup that never
 * existed.
 */
export function linkEntries(ix: Index, spans: Span[]): Entry[] {
	const out: Entry[] = [];
	for (const t of ix.catalogue.talkgroups) {
		let named = false;
		let priority = false;
		for (const s of spans) {
			if (t.id < s.from || t.id > s.to) continue;
			const fits = s.system === undefined ? ix.byId.get(t.id) === t : s.system === t.system || (ix.single && ix.byId.get(t.id) === t);
			if (!fits) continue;
			named = true;
			priority ||= s.priority;
		}
		if (named) out.push(entryOf(t, priority));
	}
	return out;
}

/** Whether two sets hold the same talkgroups with the same marks. */
export function sameSet(ix: Index, a: Entry[], b: Entry[]): boolean {
	const marks = (es: Entry[]) => new Map(resolve(ix, es).map((r) => [keyOf(r.talkgroup), r.priority]));
	const x = marks(a);
	const y = marks(b);
	if (x.size !== y.size) return false;
	for (const [k, p] of x) if (y.get(k) !== p) return false;
	return true;
}

/** A talkgroup in a set, as the catalogue shows it, with its mark. */
export type Shown = { talkgroup: Talkgroup; priority: boolean };

/**
 * Two listening sets side by side, as the catalogue shows them, for a
 * prompt that asks which one to keep (R41): an account's or a share link's
 * (`offered`) against this browser's (`current`). Counts only, plus what is
 * in one and not the other, so a prompt about a set of 1,200 talkgroups
 * stays a few lines long.
 */
export interface Comparison {
	offered: { count: number; priority: number };
	current: { count: number; priority: number };
	/** In both sets. */
	both: number;
	/** In both, marked priority in one only. */
	marks: number;
	onlyOffered: Shown[];
	onlyCurrent: Shown[];
}

export function compareSets(ix: Index, offered: Entry[], current: Entry[]): Comparison {
	const a = resolve(ix, offered);
	const b = resolve(ix, current);
	const inA = new Map(a.map((r) => [keyOf(r.talkgroup), r.priority]));
	const inB = new Map(b.map((r) => [keyOf(r.talkgroup), r.priority]));
	let both = 0;
	let marks = 0;
	for (const [k, p] of inA) {
		if (!inB.has(k)) continue;
		both++;
		if (inB.get(k) !== p) marks++;
	}
	const priority = (rs: Shown[]) => rs.filter((r) => r.priority).length;
	return {
		offered: { count: a.length, priority: priority(a) },
		current: { count: b.length, priority: priority(b) },
		both,
		marks,
		onlyOffered: a.filter((r) => !inB.has(keyOf(r.talkgroup))),
		onlyCurrent: b.filter((r) => !inA.has(keyOf(r.talkgroup)))
	};
}

/**
 * Talkgroups matching a search (R42), as the server's search does (ADR
 * 0006): by name, label, tag or decimal ID, and "fireground <n>" for a
 * fireground channel number (R130), ignoring case; a talkgroup whose
 * ID is the query first (ADR 0051), then those a field names exactly, then
 * those with a field or a word in it that starts
 * with the query, then those that contain it, each in the catalogue's
 * order. An empty query matches every talkgroup.
 */
export function search(talkgroups: Talkgroup[], query: string): Talkgroup[] {
	const q = query.trim().toLowerCase();
	if (!q) return talkgroups;
	// The talkgroup whose number is the query comes before any other (R112):
	// on a list this big you mostly search by number or by name.
	const ranks: Talkgroup[][] = [[], [], [], []];
	for (const t of talkgroups) {
		const fields = [t.name, t.label, t.tag, String(t.id), firegroundKey(t)].map((f) => f.toLowerCase());
		if (String(t.id) === q) ranks[0].push(t);
		else if (fields.some((f) => f === q)) ranks[1].push(t);
		else if (fields.some((f) => f.startsWith(q) || f.split(/\s+/).some((w) => w.startsWith(q)))) ranks[2].push(t);
		else if (fields.some((f) => f.includes(q))) ranks[3].push(t);
	}
	return ranks.flat();
}

/**
 * The one search's talkgroups (R114): the search, without quiet
 * talkgroups, apart from one whose number, name or label is exactly the
 * query; with includeQuiet, quiet ones too. As the server's search does
 * with include_quiet.
 */
export function searchShown(ix: Index, query: string, includeQuiet = false): Talkgroup[] {
	const found = search(ix.catalogue.talkgroups, query);
	if (includeQuiet || !ix.quiet) return found;
	const q = query.trim().toLowerCase();
	return found.filter((t) => !t.quiet || String(t.id) === q || t.name.toLowerCase() === q || t.label.toLowerCase() === q || firegroundKey(t) === q);
}

/**
 * What a talkgroup with a fireground channel number is also found by,
 * "fireground 540", as the server's search finds it (R130; ADR 0076): its
 * name may be shown as "FGD 540", and "Fireground" and the number still
 * find it. '' for none.
 */
export const firegroundKey = (t: Pick<Talkgroup, 'fireground_channel'>): string =>
	t.fireground_channel === null || t.fireground_channel === undefined ? '' : `fireground ${t.fireground_channel}`;
