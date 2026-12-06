// THROWAWAY (issue #240): the alongside-music test page's rules on their
// own, with no browser: web/src/lib/lab/alongside.ts. The page is
// alongside-lab.spec.ts's. Remove both with the page.
import { test, expect } from '@playwright/test';
import { ALONGSIDE_LOG_KEY, EVERY_MS, MODES, everyMs, sessionPlan, sessionText } from '../src/lib/lab/alongside.ts';
import { LOG_KEY, readLog, writeLog, type Store } from '../src/lib/lab/iphone-log.ts';

test.beforeEach(() => test.skip(test.info().project.name !== 'chromium', 'no browser: once is enough'));

test('the three ways: the baseline only resets to auto, transient wraps each sound, ambient holds for the run', () => {
	expect(MODES).toEqual(['baseline', 'transient', 'ambient']);
	expect(sessionPlan('baseline')).toEqual({ start: 'auto' });
	expect(sessionPlan('transient')).toEqual({ start: 'auto', beforeSound: 'transient', afterSound: 'auto', stop: 'auto' });
	expect(sessionPlan('ambient')).toEqual({ start: 'ambient', stop: 'auto' });
});

test('the sound plays every 20 s, or as the address says, within 2 to 600 s', () => {
	expect(EVERY_MS).toBe(20_000);
	expect(everyMs('')).toBe(20_000);
	expect(everyMs('?every=3')).toBe(3_000);
	expect(everyMs('?every=0.5')).toBe(2_000);
	expect(everyMs('?every=9999')).toBe(600_000);
	expect(everyMs('?every=abc')).toBe(20_000);
	expect(everyMs('?every=-4')).toBe(20_000);
});

test("the session reads as its type and state, or says it isn't there", () => {
	expect(sessionText(undefined)).toBe('not in this browser');
	expect(sessionText({ type: 'transient' })).toBe('type transient');
	expect(sessionText({ type: 'auto', state: 'active' })).toBe('type auto, state active');
});

test("its log is kept apart from the iPhone test page's", () => {
	const data = new Map<string, string>();
	const s: Store = { getItem: (k) => data.get(k) ?? null, setItem: (k, v) => void data.set(k, v) };
	const mine = [{ at: 1, kind: 'sound-start', text: 'test sound 1' }];
	expect(writeLog(s, mine, ALONGSIDE_LOG_KEY)).toBe(true);
	expect(ALONGSIDE_LOG_KEY).not.toBe(LOG_KEY);
	expect(readLog(s, ALONGSIDE_LOG_KEY)).toEqual(mine);
	expect(readLog(s)).toEqual([]);
});
