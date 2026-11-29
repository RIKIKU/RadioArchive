// How a patched call is named for a listener, on its own, with no browser
// (SPEC.md R16, R45; ADR 0060): web/src/lib/call/patch.ts, and the lists'
// and cards' use of it in web/src/lib/recent/search.ts. The views, with the
// whole stack, are patched.spec.ts's. All made-up talkgroups.
import { test, expect } from '@playwright/test';
import { callNameOf, patchedWithText } from '../src/lib/call/patch.ts';
import { indexOf, type Catalogue, type Talkgroup } from '../src/lib/listening/set.ts';
import { listedNameOf, type RecentCall } from '../src/lib/recent/search.ts';

test.beforeEach(() => test.skip(test.info().project.name !== 'chromium', 'no browser: once is enough'));

const tg = (id: number, name: string, more: Partial<Talkgroup> = {}): Talkgroup => ({
	id,
	label: name,
	name,
	tag: 'dispatch',
	groups: [`Group ${id}`],
	led_colour: null,
	alert: null,
	delay_minutes: 0,
	fireground_channel: null,
	...more
});
const catalogue = (ts: Talkgroup[], systems?: Catalogue['systems']) => indexOf({ systems, tags: [], groups: [], talkgroups: ts });
const ix = catalogue([tg(30508, 'VF08 - Dispatch'), tg(30513, 'VF13 - Dispatch'), tg(30540, 'CH 540')]);
const own = { id: 30508, label: 'VF08', name: 'VF08 - Dispatch' };
const call = (patched: number[]) => ({ talkgroup: own, patched });

test('a call with no patch is named by its own talkgroup, patched with nothing', () => {
	expect(callNameOf(call([]), ix, [{ id: 30513 }])).toEqual({ talkgroup: own, patchedWith: [] });
	expect(callNameOf({ talkgroup: own }, ix, [{ id: 30508 }])).toEqual({ talkgroup: own, patchedWith: [] });
});

test("the owner's report: a set with only the patched talkgroup names the call by it, patched with the recorded one", () => {
	const n = callNameOf(call([30513]), ix, [{ id: 30513 }]);
	expect(n.talkgroup.name).toBe('VF13 - Dispatch');
	expect(n.talkgroup.id).toBe(30513);
	expect(n.talkgroup.groups).toEqual(['Group 30513']);
	expect(n.patchedWith).toEqual(['VF08 - Dispatch']);
});

test('the recorded talkgroup names it when it is in the set, whatever else is', () => {
	const n = callNameOf(call([30513, 30540]), ix, [{ id: 30540 }, { id: 30513 }, { id: 30508 }]);
	expect(n.talkgroup).toBe(own);
	expect(n.patchedWith).toEqual(['VF13 - Dispatch', 'CH 540']);
});

test("several of the patch in the set, not the recorded one: the first by the set's order, the rest listed", () => {
	const n = callNameOf(call([30513, 30540]), ix, [{ id: 1 }, { id: 30540 }, { id: 30513 }]);
	expect(n.talkgroup.name).toBe('CH 540');
	expect(n.patchedWith).toEqual(['VF08 - Dispatch', 'VF13 - Dispatch']);
});

test('none of the patch in the set, or no set (a call link): the recorded talkgroup, patched with the rest', () => {
	for (const follows of [[{ id: 1 }], [], undefined]) {
		const n = callNameOf(call([30513, 30540]), ix, follows);
		expect(n.talkgroup).toBe(own);
		expect(n.patchedWith).toEqual(['VF13 - Dispatch', 'CH 540']);
	}
});

test("a talkgroup the catalogue doesn't list is never named, nor names the call", () => {
	// A hidden talkgroup's call never reaches a listener (R16, R32), but if
	// an ID the catalogue doesn't have were in a patch, it stays unnamed.
	const n = callNameOf(call([39999, 30513]), ix, [{ id: 39999 }, { id: 30513 }]);
	expect(n.talkgroup.name).toBe('VF13 - Dispatch');
	expect(n.patchedWith).toEqual(['VF08 - Dispatch']);
	expect(JSON.stringify(callNameOf(call([39999]), ix, [{ id: 39999 }]))).not.toContain('39999');
	// No catalogue yet: only the recorded talkgroup can be named.
	expect(callNameOf(call([30513]), undefined, [{ id: 30513 }])).toEqual({ talkgroup: own, patchedWith: [] });
});

test("several systems: only the call's own system's talkgroups match", () => {
	const two = catalogue(
		[tg(30508, 'VF08 - Dispatch', { system: 1 }), tg(30513, 'VF13 - Dispatch', { system: 1 }), tg(30513, 'Other 13', { system: 2 })],
		[
			{ id: 1, label: 'ONE', name: 'One' },
			{ id: 2, label: 'TWO', name: 'Two' }
		]
	);
	const c = { ...call([30513]), system: { id: 1 } };
	expect(callNameOf(c, two, [{ system: 2, id: 30513 }]).talkgroup).toBe(own);
	expect(callNameOf(c, two, [{ system: 2, id: 30513 }]).patchedWith).toEqual(['VF13 - Dispatch']);
	expect(callNameOf(c, two, [{ system: 1, id: 30513 }]).talkgroup.name).toBe('VF13 - Dispatch');
});

test('"Patched with" reads as a list', () => {
	expect(patchedWithText([])).toBe('');
	expect(patchedWithText(['A'])).toBe('Patched with A');
	expect(patchedWithText(['A', 'B'])).toBe('Patched with A and B');
	expect(patchedWithText(['A', 'B', 'C'])).toBe('Patched with A, B and C');
});

test("a list's row and a card: by the talkgroups the list follows, with the catalogue's groups", () => {
	const rc: RecentCall = {
		id: '00000000-0000-4000-8000-000000000001',
		system: { id: 1, label: 'EX', name: 'Example' },
		talkgroup: { id: 30508, label: 'VF08', name: 'VF08 - Dispatch', tag: 'dispatch' },
		patched_talkgroups: [30513],
		started_at: '2026-11-29T01:00:00.000Z',
		ended_at: '2026-11-29T01:00:05.000Z',
		duration_ms: 5000,
		in_progress: false,
		transmissions: [],
		recording: null,
		deletes_at: null
	};
	const row = listedNameOf(ix, rc, [{ id: 30513 }]);
	expect(row.name).toBe('VF13 - Dispatch');
	expect(row.talkgroup?.groups).toEqual(['Group 30513']);
	expect(row.patchedWith).toBe('Patched with VF08 - Dispatch');
	const card = listedNameOf(ix, rc);
	expect(card.name).toBe('VF08 - Dispatch');
	expect(card.talkgroup?.id).toBe(30508);
	expect(card.patchedWith).toBe('Patched with VF13 - Dispatch');
	expect(listedNameOf(ix, { ...rc, patched_talkgroups: [] }, [{ id: 30513 }])).toEqual({ name: 'VF08 - Dispatch', talkgroup: ix.byId.get(30508), patchedWith: '' });
});
