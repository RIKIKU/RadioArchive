// How the now-playing display, the dock and Avoid name a call (ADR 0060):
// a patched call by the talkgroup in the listening set that made it play,
// or, replayed from a list, by the talkgroups that list followed. Read in a
// $derived, it follows the set and the catalogue as they change.
import { callNameOf, patchedWithText, type NamedTalkgroup } from '#lib/call/patch.ts';
import { sharedCatalogue } from '#lib/listening/catalogue.svelte.ts';
import { listeningState } from '#lib/listening/state.svelte.ts';
import type { CallInfo } from './player.svelte.ts';

export interface ShownCall {
	/** The talkgroup it's named by. */
	talkgroup: NamedTalkgroup;
	/** "Patched with …", or "". */
	patchedWith: string;
}

export function shownOf(c: CallInfo): ShownCall {
	const catalogue = sharedCatalogue();
	if (c.patched?.length) catalogue.need();
	const n = callNameOf(c, catalogue.ix, c.follows ?? listeningState().saved);
	return { talkgroup: n.talkgroup, patchedWith: patchedWithText(n.patchedWith) };
}
