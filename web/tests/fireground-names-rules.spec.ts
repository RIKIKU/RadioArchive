// A fireground talkgroup's shown name, in the browser's searches, with no
// browser (SPEC.md R130; ADR 0076). The server names a talkgroup "FGD 540"
// when its name is just "Fireground"; the listener's search still finds it
// by "Fireground", by the number and by "FGD 540", as the server's search
// does, and the admin table's search finds it by its stored and its shown
// name. Made-up talkgroups only.
import { test, expect } from '@playwright/test';
import { firegroundKey, search, searchShown, indexOf, type Catalogue, type Talkgroup } from '../src/lib/listening/set.ts';
import { filterRows, noFilters, type TableRow } from '../src/lib/admin/talkgroups.ts';

test.beforeEach(() => test.skip(test.info().project.name !== 'chromium', 'no browser: once is enough'));

const talkgroup = (id: number, name: string, fireground: number | null, quiet = false): Talkgroup => ({
	id, label: `T${id}`, name, tag: 'made-up', groups: [], led_colour: null, alert: null, delay_minutes: 0, fireground_channel: fireground, quiet
});

// As the server sends them: 7001 stored "Fireground", 7002 "Strike Team",
// 7003 "Fireground 77" (already holding its number), 7004 no number.
const tgs = [
	talkgroup(7001, 'FGD 540', 540),
	talkgroup(7002, 'Strike Team 541', 541),
	talkgroup(7003, 'Fireground 77', 77),
	talkgroup(7004, 'Made-up dispatch', null)
];
const ids = (ts: Talkgroup[]) => ts.map((t) => t.id);

test('"fireground <n>" is what a talkgroup with a fireground number is also found by', () => {
	expect(firegroundKey(tgs[0])).toBe('fireground 540');
	expect(firegroundKey(tgs[3])).toBe('');
});

test('the search finds a fireground talkgroup by "Fireground", its number and its shown name', () => {
	expect(ids(search(tgs, 'Fireground'))).toEqual([7001, 7002, 7003]);
	expect(ids(search(tgs, 'FGD 540'))).toEqual([7001]);
	expect(ids(search(tgs, 'fgd'))).toEqual([7001]);
	expect(ids(search(tgs, '540'))).toEqual([7001]);
	expect(ids(search(tgs, 'fireground 541'))).toEqual([7002]);
	expect(ids(search(tgs, 'strike'))).toEqual([7002]);
	expect(ids(search(tgs, 'dispatch'))).toEqual([7004]);
});

test('a quiet fireground talkgroup is found by an exact "Fireground <n>" or its shown name', () => {
	const catalogue: Catalogue = {
		quiet_window_days: 30, tags: ['made-up'], groups: [],
		talkgroups: [talkgroup(7001, 'FGD 540', 540, true), tgs[3]]
	};
	const ix = indexOf(catalogue);
	expect(ids(searchShown(ix, 'fireground'))).toEqual([]);
	expect(ids(searchShown(ix, 'Fireground 540'))).toEqual([7001]);
	expect(ids(searchShown(ix, 'fgd 540'))).toEqual([7001]);
});

test("the admin table's search finds a talkgroup by its stored name and its shown name", () => {
	const row = (id: number, name: string, shown?: string): TableRow => ({
		system_id: 1, id, label: `T${id}`, name, shown_name: shown, tag: 'made-up', groups: [], state: 'public', unreviewed: false,
		delay_minutes: 0, alert: null, led_colour: null, sort_order: 0, fireground_channel: 540, type: '', frequency: null,
		last_heard_at: null, calls_30_days: 0
	});
	const rows = [row(7001, 'Fireground', 'FGD 540'), row(7004, 'Made-up dispatch')];
	const found = (q: string) => filterRows(rows, { ...noFilters(), q }, Date.now()).map((r) => r.id);
	expect(found('fireground')).toEqual([7001]);
	expect(found('FGD 540')).toEqual([7001]);
	expect(found('dispatch')).toEqual([7004]);
});
