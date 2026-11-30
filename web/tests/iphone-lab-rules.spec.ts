// THROWAWAY (issue #201): the iPhone test page's log on its own, with no
// browser: web/src/lib/lab/iphone-log.ts. The page is iphone-lab.spec.ts's.
// Remove both with the page.
import { test, expect } from '@playwright/test';
import { LOG_KEY, appended, gapMs, logText, readLog, standaloneText, writeLog, type LogEntry, type Store } from '../src/lib/lab/iphone-log.ts';

test.beforeEach(() => test.skip(test.info().project.name !== 'chromium', 'no browser: once is enough'));

const memory = (): Store & { data: Map<string, string> } => {
	const data = new Map<string, string>();
	return { data, getItem: (k) => data.get(k) ?? null, setItem: (k, v) => void data.set(k, v) };
};
const entry = (at: number, kind = 'env', text = `t${at}`): LogEntry => ({ at, kind, text });

test('the log is kept and read back, and a store that throws or holds rubbish gives none', () => {
	const s = memory();
	const log = [entry(1), entry(2, 'call-start', 'abc')];
	expect(writeLog(s, log)).toBe(true);
	expect(readLog(s)).toEqual(log);
	expect(readLog(undefined)).toEqual([]);
	s.data.set(LOG_KEY, '{not json');
	expect(readLog(s)).toEqual([]);
	s.data.set(LOG_KEY, JSON.stringify({ v: 2, entries: log }));
	expect(readLog(s)).toEqual([]);
	s.data.set(LOG_KEY, JSON.stringify({ v: 1, entries: [entry(3), { at: 'x' }, null] }));
	expect(readLog(s)).toEqual([entry(3)]);
	const throwing: Store = {
		getItem: () => {
			throw new Error('denied');
		},
		setItem: () => {
			throw new Error('full');
		}
	};
	expect(readLog(throwing)).toEqual([]);
	expect(writeLog(throwing, log)).toBe(false);
	expect(writeLog(undefined, log)).toBe(false);
});

test('the oldest entries go past the most kept', () => {
	let log: LogEntry[] = [];
	for (let i = 0; i < 5; i++) log = appended(log, entry(i), 3);
	expect(log.map((e) => e.at)).toEqual([2, 3, 4]);
});

test('the results are a heading, then a line per entry with its time, oldest first', () => {
	const at = new Date(2026, 11, 1, 21, 5, 9, 42).getTime();
	const text = logText([entry(at, 'call-start', 'abc'), entry(at + 1000, 'call-end', 'abc')], ['RadioArchive iPhone test', 'user agent: X']);
	const lines = text.trimEnd().split('\n');
	expect(lines[0]).toBe('RadioArchive iPhone test');
	expect(lines[1]).toBe('user agent: X');
	expect(lines[2]).toBe('');
	expect(lines[3]).toBe('2026-12-01 21:05:09.042  call-start   abc');
	expect(lines[4]).toMatch(/^2026-12-01 21:05:10\.042 {2}call-end {5}abc$/);
});

test('a gap is 20 to 40 s', () => {
	expect(gapMs(0)).toBe(20_000);
	expect(gapMs(0.5)).toBe(30_000);
	expect(gapMs(0.99999)).toBeLessThanOrEqual(40_000);
	expect(gapMs(-1)).toBe(20_000);
	expect(gapMs(2)).toBe(40_000);
});

test('standalone is said either way iOS or the display mode says it', () => {
	expect(standaloneText(true, false)).toMatch(/^STANDALONE/);
	expect(standaloneText(undefined, true)).toMatch(/^STANDALONE.*n\/a/);
	expect(standaloneText(false, false)).toMatch(/^in the browser; navigator.standalone=false/);
});
