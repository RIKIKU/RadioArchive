/// <reference types="node" />
// THROWAWAY (issue #240): the alongside-music test page, /lab/alongside, in
// WebKit as an iPhone, against the binary. It plays a test sound again and
// again with no press, through the app's own output (carried by an audio
// element, as on an iPhone), sets Safari's audio session as each way says,
// logs it all with times, keeps the log and the notes over a reload, and
// gives them back as text. Playwright's WebKit may have no
// navigator.audioSession, so most tests give the page a stand-in that
// records each type it's set to. Remove it with the page.
//
// With RA_SHOTS set to a folder, it saves phone screenshots there.
import { test, expect, devices, type Page } from '@playwright/test';
import { analyze } from './axe.ts';
import { sendCalls, seconds } from './live.ts';

const { defaultBrowserType, ...iPhone } = devices['iPhone 15'];
test.use(iPhone);
test.beforeEach(() => test.skip(test.info().project.name !== 'webkit', "an iPhone's browser is WebKit"));

const logText = (page: Page) => page.getByRole('list', { name: 'Log' }).innerText();
const count = async (page: Page, re: RegExp) => ((await logText(page)).match(new RegExp(re, 'g')) ?? []).length;
const types = (page: Page) => page.evaluate(() => (window as unknown as { __types: string[] }).__types.join(','));

async function shot(page: Page, name: string) {
	const dir = process.env.RA_SHOTS;
	if (dir) await page.screenshot({ path: `${dir}/${name}.png`, fullPage: false });
}

/** A stand-in for Safari's navigator.audioSession that records each type set. */
async function fakeSession(page: Page) {
	await page.addInitScript(() => {
		const set: string[] = [];
		let type = 'auto';
		const s = new EventTarget();
		Object.defineProperty(s, 'type', {
			get: () => type,
			set: (v: string) => {
				type = v;
				set.push(v);
			}
		});
		Object.defineProperty(s, 'state', { value: 'inactive', writable: true });
		Object.defineProperty(navigator, 'audioSession', { value: s, configurable: true });
		(window as unknown as { __types: string[] }).__types = set;
	});
}

async function start(page: Page, way: RegExp) {
	await page.getByLabel(way).check();
	await page.getByRole('button', { name: 'Start', exact: true }).click();
}
const stop = (page: Page) => page.getByRole('button', { name: 'Stop', exact: true }).click();

test('the page explains itself, shows the audio session, is not in the menu, and passes axe', async ({ page }) => {
	await page.goto('/lab/alongside');
	await expect(page.getByRole('heading', { name: 'Alongside music test', level: 1 })).toBeVisible();
	await expect(page.getByRole('heading', { name: 'What to try' })).toBeVisible();
	await expect(page.getByText(/Lock the phone for 5 minutes/)).toBeVisible();
	await expect(page.getByText(/^Audio session: /)).toBeVisible();
	await expect(page.getByRole('link', { name: /Alongside/ })).toHaveCount(0);
	const log = page.getByRole('list', { name: 'Log' });
	await expect(log).toContainText('page opened: /lab/alongside');
	await expect(log).toContainText('audio path: routed');
	await expect(log).toContainText(/audio session: (type |not in this browser)/);
	await shot(page, 'lab-alongside-ready');
	for (const theme of ['light', 'dark']) {
		await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);
		expect((await analyze(page)).violations, theme).toEqual([]);
		expect(await page.evaluate(() => document.documentElement.scrollWidth), 'no sideways scroll').toBeLessThanOrEqual(page.viewportSize()!.width);
	}
	await page.evaluate(() => (document.documentElement.dataset.theme = 'dark'));
	await shot(page, 'lab-alongside-dark');
});

test('way 1, the baseline: the test sound plays again with no press, through the audio element, and the session is only reset', async ({ page }) => {
	test.setTimeout(60_000);
	await fakeSession(page);
	await page.goto('/lab/alongside?every=3');
	await expect(page.getByText('Audio session: type auto, state inactive', { exact: true })).toBeVisible();
	await start(page, /1\. as the app plays today/);
	const log = page.getByRole('list', { name: 'Log' });
	await expect(log).toContainText('test sound: routed');
	await expect(log).toContainText(/sound-start +test sound 1 /);
	await expect.poll(() => count(page, /sound-end +test sound \d+ ended/), { timeout: 30_000 }).toBeGreaterThanOrEqual(2);
	await expect(log).toContainText(/sound-start +test sound 2 /);
	await expect(page.locator('audio[data-radioarchive-output]')).toHaveCount(1);
	const title = await page.evaluate(() => navigator.mediaSession?.metadata?.title ?? null);
	if (title !== null) expect(title).toMatch(/^Test sound \d+$/);
	await shot(page, 'lab-alongside-playing');
	await stop(page);
	await expect(log).toContainText(/stopped \(tone\): \d+ sounds started, \d+ ended/);
	await expect(page.locator('audio[data-radioarchive-output]')).toHaveCount(0);
	expect(await types(page)).toBe('auto');
});

test('way 2: "transient" before each sound and "auto" after, logged', async ({ page }) => {
	test.setTimeout(60_000);
	await fakeSession(page);
	await page.goto('/lab/alongside?every=4');
	await start(page, /2\. "transient" before each sound/);
	const log = page.getByRole('list', { name: 'Log' });
	await expect(log).toContainText(/session +type auto -> transient \(before sound 1;/);
	await expect.poll(() => count(page, /session +type transient -> auto \(after sound/), { timeout: 30_000 }).toBeGreaterThanOrEqual(2);
	await expect(page.getByText(/^Audio session: type (auto|transient)/)).toBeVisible();
	await stop(page);
	expect(await types(page)).toMatch(/^auto(,transient,auto)+(,transient)?(,auto)?$/);
});

test('way 3: "ambient" for the whole run, "auto" once stopped', async ({ page }) => {
	test.setTimeout(60_000);
	await fakeSession(page);
	await page.goto('/lab/alongside?every=3');
	await start(page, /3\. "ambient" for the whole run/);
	const log = page.getByRole('list', { name: 'Log' });
	await expect(log).toContainText(/session +type auto -> ambient \(start;/);
	await expect.poll(() => count(page, /sound-end +test sound/), { timeout: 30_000 }).toBeGreaterThanOrEqual(2);
	expect(await types(page)).toBe('ambient');
	await stop(page);
	expect(await types(page)).toBe('ambient,auto');
});

test('stopping the audio between sounds pauses the element after each, and plays it for the next', async ({ page }) => {
	test.setTimeout(60_000);
	await fakeSession(page);
	await page.goto('/lab/alongside?every=6');
	await page.getByText('More choices (only if asked)').click();
	await page.getByLabel('Stop the audio between test sounds').check();
	await start(page, /2\. "transient"/);
	const el = page.locator('audio[data-radioarchive-output]');
	await expect(page.getByRole('list', { name: 'Log' })).toContainText(/sound-end +test sound 1 ended/, { timeout: 15_000 });
	expect(await el.evaluate((e: HTMLAudioElement) => e.paused)).toBe(true);
	await expect(page.getByRole('list', { name: 'Log' })).toContainText(/sound-start +test sound 2 .*element playing/, { timeout: 15_000 });
	expect(await logText(page)).not.toMatch(/paused, not by the page/);
	await stop(page);
});

test('pause and resume, the counts, the notes and the log over a reload, and the results as text', async ({ page }) => {
	test.setTimeout(60_000);
	await page.goto('/lab/alongside?every=3');
	await start(page, /1\./);
	await expect(page.getByText(/^Test sounds: 1 started/)).toBeVisible();
	await page.getByRole('button', { name: 'Pause', exact: true }).click();
	await expect(page.getByText('Paused.')).toBeVisible();
	await page.getByRole('button', { name: 'Resume', exact: true }).click();
	await expect(page.getByRole('list', { name: 'Log' })).toContainText(/sound-start +test sound 2 /);
	await stop(page);
	await page.getByRole('textbox', { name: /Your notes/ }).fill('Way 1: music paused. 15 heard.');
	const kept = await count(page, /sound-start/);
	await page.reload();
	await expect(page.getByRole('list', { name: 'Log' })).toContainText('page opened: /lab/alongside');
	expect(await count(page, /sound-start/)).toBe(kept);
	await expect(page.getByRole('textbox', { name: /Your notes/ })).toHaveValue('Way 1: music paused. 15 heard.');
	await page.getByText('The results as text').click();
	const text = await page.getByRole('textbox', { name: 'The results as text' }).inputValue();
	expect(text).toMatch(/^RadioArchive alongside-music test \(issue #240\)\n/);
	expect(text).toContain('user agent: ');
	expect(text).toMatch(/audio session: /);
	expect(text).toContain('Notes:\nWay 1: music paused. 15 heard.');
	expect(text).toMatch(/sound-start +test sound 1 /);
});

test('@live live calls, way 2: "transient" as a call starts and "auto" once none plays', async ({ page }) => {
	test.setTimeout(90_000);
	await fakeSession(page);
	await page.goto('/lab/alongside');
	await page.getByText('More choices (only if asked)').click();
	await page.getByLabel('Live calls, as the Listen page plays them').check();
	await page.getByLabel('Every public talkgroup').check();
	await expect(page.getByRole('button', { name: 'Start', exact: true })).toBeEnabled();
	await start(page, /2\. "transient"/);
	const log = page.getByRole('list', { name: 'Log' });
	await expect(log).toContainText('feed connected', { timeout: 15_000 });
	await expect(log).toContainText('live: routed');
	await sendCalls([{ unit: 5001, atMs: 200, pcm: seconds(2) }]);
	await expect(log).toContainText(/call +call 1: Dispatch North/, { timeout: 30_000 });
	await expect(log).toContainText(/session +type auto -> transient \(before call 1;/);
	await expect(log).toContainText(/call-end +\S+ played out/, { timeout: 30_000 });
	await expect(log).toContainText(/session +type transient -> auto \(no call playing;/, { timeout: 15_000 });
	await stop(page);
	await expect(log).toContainText('stopped (live)');
	expect(await types(page)).toMatch(/^auto,transient,auto(,auto)?$/);
});
