/// <reference types="node" />
// THROWAWAY (issue #201): the iPhone test page, /lab/iphone, in WebKit as
// an iPhone, against the binary with the test fixture's made-up recent
// calls (silent recordings). It plays calls one after another with no
// press between them, logs them with times, keeps the log over a reload,
// sets the Media Session, and offers Add to Home Screen's manifest and
// icon. Remove it with the page.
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

async function shot(page: Page, name: string) {
	const dir = process.env.RA_SHOTS;
	if (dir) await page.screenshot({ path: `${dir}/${name}.png`, fullPage: false });
}

test('the page plays recent calls one after another, logs them, keeps the log over a reload, and sets the Media Session', async ({ page }) => {
	test.setTimeout(120_000);
	await page.goto('/lab/iphone');
	await expect(page.getByRole('heading', { name: 'iPhone test', level: 1 })).toBeVisible();
	await expect(page.getByText('Running in the browser')).toBeVisible();
	// Not in the menu.
	await expect(page.getByRole('link', { name: /iPhone/ })).toHaveCount(0);
	const log = page.getByRole('list', { name: 'Log' });
	await expect(log).toContainText('user agent:');
	await expect(log).toContainText('in the browser');
	await expect(log).toContainText(/\d+ recent calls with recordings/);
	await shot(page, 'lab-iphone-ready');

	const start = page.getByRole('button', { name: 'Start', exact: true });
	await expect(start).toBeEnabled();
	await start.click();
	// Two calls, the second with no press: each one's start and end are logged.
	await expect.poll(() => count(page, /call-end +\S+ played out \(replay/), { timeout: 60_000 }).toBeGreaterThanOrEqual(2);
	expect(await count(page, /call-start +\S+ first audio \(replay/)).toBeGreaterThanOrEqual(2);
	await expect(log).toContainText(/next +call 2 /);
	// The lock screen's: the call playing, with a picture.
	const meta = await page.evaluate(() => {
		const m = navigator.mediaSession?.metadata;
		return m ? { title: m.title, artist: m.artist, art: m.artwork.length } : null;
	});
	if (meta) {
		expect(meta.title).toMatch(/Dispatch North|Fireground 41/);
		expect(meta.artist).toMatch(/^TG /);
		expect(meta.art).toBe(1);
	}
	await shot(page, 'lab-iphone-playing');
	await page.evaluate(() => {
		document.getElementById('log-heading')!.scrollIntoView({ block: 'start' });
		window.scrollBy(0, -80);
	});
	await shot(page, 'lab-iphone-log');
	await page.getByRole('button', { name: 'Stop', exact: true }).click();
	await expect(log).toContainText('stopped (recent)');

	// Through an audio element: the context says so, and calls still play.
	await page.getByLabel("The site's player through an audio element").check();
	await page.getByRole('button', { name: 'Start', exact: true }).click();
	await expect(log).toContainText('made (through the audio element)');
	const before = await count(page, /call-end +\S+ played out/);
	await expect.poll(() => count(page, /call-end +\S+ played out/), { timeout: 30_000 }).toBeGreaterThan(before);
	await page.getByRole('button', { name: 'Stop', exact: true }).click();

	// The recording in an element: its start is logged, or why it couldn't.
	await page.getByLabel('The recording file in an audio element').check();
	await page.getByRole('button', { name: 'Start', exact: true }).click();
	await expect(log).toContainText(/element playing|call element error|play\(\) refused/, { timeout: 30_000 });
	await page.getByRole('button', { name: 'Stop', exact: true }).click();

	// The log lasts a reload, and the results hold the heading.
	const kept = await count(page, /call-start/);
	await page.reload();
	await expect(log).toContainText('page opened: /lab/iphone');
	expect(await count(page, /call-start/)).toBe(kept);
	await page.getByText('The results as text').click();
	const text = await page.getByRole('textbox', { name: 'The results as text' }).inputValue();
	expect(text).toMatch(/^RadioArchive iPhone test \(issue #201\)\n/);
	expect(text).toContain('user agent: ');
	expect(text).toMatch(/call-end +\S+ played out/);
});

test('waiting between calls: the gap is logged, and the next call needs no press', async ({ page }) => {
	await page.goto('/lab/iphone');
	await page.getByLabel(/Wait 20–40 s between calls/).check();
	await expect(page.getByRole('button', { name: 'Start', exact: true })).toBeEnabled();
	await page.getByRole('button', { name: 'Start', exact: true }).click();
	await expect(page.getByRole('list', { name: 'Log' })).toContainText(/gap +\d+ s of silence before the next call/, { timeout: 30_000 });
	await expect(page.getByText(/^Waiting \d+ s before the next call/)).toBeVisible();
	await shot(page, 'lab-iphone-gap');
	// Next skips the gap.
	await page.getByRole('button', { name: 'Next', exact: true }).click();
	await expect(page.getByRole('list', { name: 'Log' })).toContainText(/next +call 2 /);
	await page.getByRole('button', { name: 'Stop', exact: true }).click();
});

test("Add to Home Screen: the manifest, its icons and Apple's tags; the page passes axe", async ({ page }) => {
	await page.goto('/lab/iphone');
	await expect(page.locator('link[rel="manifest"]')).toHaveAttribute('href', '/lab/manifest.json');
	await expect(page.locator('link[rel="apple-touch-icon"]')).toHaveAttribute('href', /\/lab\/icon-180\.png$/);
	await expect(page.locator('meta[name="apple-mobile-web-app-capable"]')).toHaveAttribute('content', 'yes');
	const m = await (await page.request.get('/lab/manifest.json')).json();
	expect(m).toMatchObject({ name: 'RadioArchive', display: 'standalone', start_url: '/lab/iphone' });
	for (const i of m.icons as { src: string }[]) {
		const r = await page.request.get(i.src);
		expect(r.status(), i.src).toBe(200);
		expect(r.headers()['content-type']).toBe('image/png');
	}
	// Only this page offers it: the app's own pages don't.
	await page.goto('/recent');
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	await expect(page.locator('link[rel="manifest"]')).toHaveCount(0);

	await page.goto('/lab/iphone');
	await expect(page.getByRole('list', { name: 'Log' })).toContainText(/recent calls with recordings/);
	for (const theme of ['light', 'dark']) {
		await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);
		expect((await analyze(page)).violations, theme).toEqual([]);
		expect(await page.evaluate(() => document.documentElement.scrollWidth), 'no sideways scroll').toBeLessThanOrEqual(page.viewportSize()!.width);
	}
	await page.evaluate(() => (document.documentElement.dataset.theme = 'dark'));
	await shot(page, 'lab-iphone-dark');
});

test('@live live, through an audio element: the dock\'s player plays a live call, logged, and the lock screen names it', async ({ page }) => {
	test.setTimeout(90_000);
	await page.goto('/lab/iphone');
	await page.getByLabel('Live, as the Listen page plays').check();
	await page.getByLabel('Every public talkgroup').check();
	await page.getByLabel('Through an audio element').check();
	await expect(page.getByRole('button', { name: 'Start', exact: true })).toBeEnabled();
	await page.getByRole('button', { name: 'Start', exact: true }).click();
	const log = page.getByRole('list', { name: 'Log' });
	await expect(log).toContainText('made (through the audio element)');
	await expect(log).toContainText('feed connected', { timeout: 15_000 });
	await sendCalls([{ unit: 5001, atMs: 200, pcm: seconds(2) }]);
	await expect(log).toContainText(/call-start +\S+ first audio \(live player/, { timeout: 30_000 });
	await expect(log).toContainText(/call-end +\S+ played out \(live player/, { timeout: 30_000 });
	await expect(log).toContainText('metadata: Dispatch North');
	await page.getByRole('button', { name: 'Stop', exact: true }).click();
	await expect(log).toContainText('stopped (live)');
});
