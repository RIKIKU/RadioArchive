// How a patched call is named for a listener (SPEC.md R16, R45; ADR 0060).
// On a Motorola P25 patch the traffic is granted on the supergroup, so the
// call is recorded once, under it, with the patch's other talkgroups beside
// it (ADR 0002): which talkgroup the speaker keyed up on can't be known. A
// listener with only one of the others in their set heard the call because
// of that one, so that's the name they see:
//
// - The call's own talkgroup, if it's in the talkgroups the view follows.
// - Else the first of those, in their order, that's in the patch.
// - Else (none of them is, or the view follows none: a call link, a
//   conversation) the call's own talkgroup.
//
// Under it, "Patched with" names the patch's other talkgroups. Only public
// talkgroups are named: those the catalogue lists. The gate already keeps
// any call with a hidden talkgroup in its patch from listeners (R16, R32);
// a patched ID the system doesn't list isn't in the catalogue either, so it
// is left out rather than shown as a bare number.
//
// Nothing here touches the page or the network, so it can be tested on its
// own (tests/patch-rules.spec.ts).

import { keyIn, type TalkgroupKey } from '#lib/audio/queue.ts';
import { find, type Index } from '#lib/listening/set.ts';
import type { LedLooks } from '#lib/led.ts';

/** A talkgroup as a call names it: call events' shape (ADR 0007), which the catalogue's also fits. */
export interface NamedTalkgroup {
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

/** What naming needs of a call. */
export interface PatchedCall<T extends NamedTalkgroup = NamedTalkgroup> {
	talkgroup: T;
	/** The other talkgroups of its patch (R16). */
	patched?: readonly number[];
	/** Its system, when the deployment has several (R15). */
	system?: { id: number };
}

/** A call as a listener sees it named. */
export interface CallName {
	/** The talkgroup it's named by. */
	talkgroup: NamedTalkgroup;
	/** The patch's other public talkgroups' names, in the call's order; empty: no patch. */
	patchedWith: string[];
}

/** "Patched with A, B and C", or "" for no patch. */
export function patchedWithText(names: readonly string[]): string {
	if (!names.length) return '';
	const list = names.length === 1 ? names[0] : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
	return `Patched with ${list}`;
}

/**
 * The name of a call for a view that follows the talkgroups in follows
 * (the listening set, or a list's filter), in their order: undefined or
 * empty for a view that follows none. ix is the catalogue, for the patch's
 * other talkgroups; without it only the call's own talkgroup can be named.
 */
export function callNameOf(c: PatchedCall, ix: Index | undefined, follows?: readonly TalkgroupKey[]): CallName {
	const own = c.talkgroup;
	const system = c.system?.id;
	const keyOf = (id: number): TalkgroupKey => (system === undefined ? { id } : { system, id });
	const others = [...new Set(c.patched ?? [])].filter((id) => id !== own.id);
	const known = new Map<number, NamedTalkgroup>();
	for (const id of others) {
		const t = ix && find(ix, keyOf(id));
		if (t) known.set(id, t);
	}
	let by: NamedTalkgroup = own;
	if (follows?.length && !keyIn(keyOf(own.id), follows)) {
		const first = follows.map((f) => others.find((id) => known.has(id) && keyIn(keyOf(id), [f]))).find((id) => id !== undefined);
		if (first !== undefined) by = known.get(first)!;
	}
	const patchedWith = [own, ...others.map((id) => known.get(id))]
		.filter((t): t is NamedTalkgroup => !!t && t !== by)
		.map((t) => t.name || t.label || String(t.id));
	return { talkgroup: by, patchedWith };
}
