// THROWAWAY (issue #201): the iPhone test page's log (/lab/iphone). It
// keeps what happened, with times, in this browser's storage so it lasts a
// reload, and gives it back as text to copy and send to the owner. The
// alongside-music test page (/lab/alongside, #240) keeps its own log with
// it, under its own key. Remove it with the last of those pages.
//
// Nothing here touches the page or the network, so it can be tested on its
// own (tests/iphone-lab-rules.spec.ts).

export const LOG_KEY = 'radioarchive.lab.iphone-log';
/** The most entries kept: the oldest go first. */
export const LOG_MAX = 2000;

export interface LogEntry {
	/** Unix ms. */
	at: number;
	/** A short word for what it is: call-start, call-end, error, visibility... */
	kind: string;
	text: string;
}

/** Where the log is kept: localStorage, or anything with the same two calls. */
export interface Store {
	getItem(k: string): string | null;
	setItem(k: string, v: string): void;
}

/** The log kept in store (under key), or none if it's missing, unreadable or the store throws. */
export function readLog(store: Store | undefined, key = LOG_KEY): LogEntry[] {
	try {
		const kept = JSON.parse(store?.getItem(key) ?? 'null');
		if (kept?.v !== 1 || !Array.isArray(kept.entries)) return [];
		return kept.entries.filter((e: LogEntry) => typeof e?.at === 'number' && typeof e.kind === 'string' && typeof e.text === 'string');
	} catch {
		return [];
	}
}

/** Keeps the log in store. False if it couldn't (storage off, or full). */
export function writeLog(store: Store | undefined, entries: readonly LogEntry[], key = LOG_KEY): boolean {
	try {
		if (!store) return false;
		store.setItem(key, JSON.stringify({ v: 1, entries }));
		return true;
	} catch {
		return false;
	}
}

/** The log with one more entry, the oldest dropped past max. */
export function appended(entries: readonly LogEntry[], e: LogEntry, max = LOG_MAX): LogEntry[] {
	const out = [...entries, e];
	return out.length > max ? out.slice(out.length - max) : out;
}

const pad = (n: number, w = 2) => String(n).padStart(w, '0');

/** A time as the log shows it: the phone's local time to the millisecond. */
export function stamp(at: number): string {
	const d = new Date(at);
	return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`;
}

/** One line of the log as text. */
export const lineOf = (e: LogEntry): string => `${stamp(e.at)}  ${e.kind.padEnd(12)} ${e.text}`;

/** The log as text to copy: a heading (what ran where), then a line per entry, oldest first. */
export function logText(entries: readonly LogEntry[], heading: readonly string[] = []): string {
	return [...heading, '', ...entries.map(lineOf)].join('\n') + '\n';
}

/** How long the gap before the next call is, in ms, for a random r in [0, 1): 20 to 40 s. */
export const gapMs = (r: number): number => Math.round(20_000 + Math.min(Math.max(r, 0), 1) * 20_000);

/** How the page is running: from the home screen (standalone) or in the browser. */
export function standaloneText(navigatorStandalone: boolean | undefined, displayStandalone: boolean): string {
	const ios = navigatorStandalone === undefined ? 'navigator.standalone n/a' : `navigator.standalone=${navigatorStandalone}`;
	return `${navigatorStandalone || displayStandalone ? 'STANDALONE (home screen)' : 'in the browser'}; ${ios}; display-mode standalone=${displayStandalone}`;
}
