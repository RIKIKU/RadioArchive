// THROWAWAY (issue #240): the rules of the alongside-music test page,
// /lab/alongside. Can the home-screen app play calls alongside a music
// app on an iPhone, lowering the music for each call as navigation prompts
// do? The page tries three ways, one at a time, and the iPhone tester notes
// what the music does. Remove it with the page once the results are in.
//
// Nothing here touches the page or the network, so it can be tested on its
// own (tests/alongside-lab-rules.spec.ts).

/** Where the page keeps its log: not the iPhone test page's. */
export const ALONGSIDE_LOG_KEY = 'radioarchive.lab.alongside-log';
/** Where the page keeps the tester's notes. */
export const ALONGSIDE_NOTES_KEY = 'radioarchive.lab.alongside-notes';

/**
 * The three ways to try:
 * - baseline: ADR 0071's path as it is, Safari's audio session left alone;
 * - transient: the session's type "transient" before each sound or call, "auto" after;
 * - ambient: "ambient" for the whole run.
 */
export type Mode = 'baseline' | 'transient' | 'ambient';

export const MODES: readonly Mode[] = ['baseline', 'transient', 'ambient'];

/** What the log and the results call each way. */
export const modeName: Record<Mode, string> = {
	baseline: '1. as the app plays today (no audio session change)',
	transient: '2. "transient" before each sound, "auto" after',
	ambient: '3. "ambient" for the whole run'
};

/** What navigator.audioSession.type is set to, and when; undefined leaves it. */
export interface SessionPlan {
	start?: string;
	beforeSound?: string;
	afterSound?: string;
	stop?: string;
}

/** When a way sets the session's type. Every way starts from "auto", so a run before it leaves nothing behind. */
export function sessionPlan(mode: Mode): SessionPlan {
	switch (mode) {
		case 'baseline':
			return { start: 'auto' };
		case 'transient':
			return { start: 'auto', beforeSound: 'transient', afterSound: 'auto', stop: 'auto' };
		case 'ambient':
			return { start: 'ambient', stop: 'auto' };
	}
}

/** How often the test sound plays, by default. */
export const EVERY_MS = 20_000;

/**
 * How often the test sound plays: `?every=<seconds>` in the page's address
 * (2 to 600 s, for the browser tests), else every 20 s.
 */
export function everyMs(search: string): number {
	const v = Number(new URLSearchParams(search).get('every'));
	if (!Number.isFinite(v) || v <= 0) return EVERY_MS;
	return Math.round(Math.min(Math.max(v, 2), 600) * 1000);
}

/** How the session reads, for the page and the log. */
export function sessionText(s: { type?: string; state?: string } | undefined): string {
	if (!s) return 'not in this browser';
	return `type ${s.type ?? '?'}${s.state ? `, state ${s.state}` : ''}`;
}
