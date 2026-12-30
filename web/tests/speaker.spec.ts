// Play on a speaker (SPEC.md R142, A74; ADR 0081): the one control on the
// Listen page, against the binary's own stream. No Cast or AirPlay speaker
// is here: the browser's list of them is made up, the stream it plays isn't.
import { test, expect, type Page, type Response } from '@playwright/test';
import { analyze } from './axe.ts';

const SAVED = 'radioarchive.listening-set';
const STREAM = '/api/v1/stream.mp3';

const button = (page: Page) => page.getByRole('button', { name: 'Play on a speaker' });

/** What the browser can do: Cast's list answering prompt, Safari's AirPlay, or neither. */
type Browser = { cast?: 'picked' | 'cancelled' | 'none'; airplay?: boolean };

async function openListen(page: Page, set: object[], as: Browser = {}) {
	await page.addInitScript((as) => {
		const w = window as unknown as { copied: string[]; prompted: number; remote: EventTarget };
		w.copied = [];
		w.prompted = 0;
		Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async (t: string) => void w.copied.push(t) } });
		const proto = HTMLMediaElement.prototype as unknown as Record<string, unknown>;
		delete proto.remote;
		delete proto.webkitShowPlaybackTargetPicker;
		delete (window as unknown as Record<string, unknown>).WebKitPlaybackTargetAvailabilityEvent;
		if (as.airplay) proto.webkitShowPlaybackTargetPicker = () => undefined;
		if (as.cast) {
			w.remote = Object.assign(new EventTarget(), {
				prompt: async () => {
					w.prompted++;
					if (as.cast === 'cancelled') throw new DOMException('closed', 'NotAllowedError');
					if (as.cast === 'none') throw new DOMException('none', 'NotFoundError');
				}
			});
			Object.defineProperty(proto, 'remote', { configurable: true, get: () => w.remote });
		}
	}, as);
	const streams: Response[] = [];
	page.on('response', (r) => {
		if (new URL(r.url()).pathname === STREAM) streams.push(r);
	});
	await page.addInitScript(([k, v]) => localStorage.setItem(k, v), [SAVED, JSON.stringify({ v: 1, talkgroups: set })] as const);
	await page.goto('/');
	await expect(button(page)).toBeVisible();
	return streams;
}

test('one button; Copy stream link copies the set as a share link has it, and nothing opens the stream', async ({ page, baseURL }) => {
	const streams = await openListen(page, [{ id: 1001 }, { id: 1002, priority: true }]);
	await expect(page.getByRole('button', { name: 'Copy stream link' })).toBeHidden();
	await button(page).click();
	await expect(button(page)).toHaveAttribute('aria-expanded', 'true');
	await page.getByRole('button', { name: 'Copy stream link' }).click();
	await expect(page.getByText('Stream link copied.')).toBeVisible();
	const link = `${new URL(baseURL!).origin}${STREAM}?set=1001,1002p`;
	expect(await page.evaluate(() => (window as unknown as { copied: string[] }).copied)).toEqual([link]);
	// What was copied plays.
	const head = await page.request.head(link);
	expect(head.status()).toBe(200);
	expect(head.headers()['content-type']).toBe('audio/mpeg');
	// Neither sender in this browser: neither offered.
	await expect(page.getByRole('button', { name: 'Cast…' })).toHaveCount(0);
	await expect(page.locator('#speaker-panel audio')).toHaveCount(0);
	expect(streams).toEqual([]);
});

test('an empty set has nothing to play', async ({ page }) => {
	await openListen(page, []);
	await button(page).click();
	await expect(page.getByText('Switch on some talkgroups first.')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Copy stream link' })).toHaveCount(0);
});

test('Cast: the stream opens on the press, and plays once a speaker is picked, until stopped', async ({ page }) => {
	test.skip(test.info().project.name === 'firefox', 'Firefox has no Cast');
	const streams = await openListen(page, [{ id: 1001 }], { cast: 'picked' });
	await button(page).click();
	expect(streams.length).toBe(0);
	await page.getByRole('button', { name: 'Cast…' }).click();
	await expect(page.getByRole('button', { name: 'Stop casting' })).toBeVisible({ timeout: 15_000 });
	expect(streams.length).toBeGreaterThan(0);
	expect(new URL(streams[0].url()).search).toBe('?set=1001');
	await page.getByRole('button', { name: 'Stop casting' }).click();
	await expect(page.getByRole('button', { name: 'Cast…' })).toBeVisible();
	await expect(page.locator('#speaker-panel [role=status]')).toHaveText('');
});

for (const [cast, said] of [
	['none', 'No Cast speakers found on this network.'],
	['cancelled', '']
] as const) {
	test(`Cast: ${cast} lets go of the stream`, async ({ page }) => {
		const streams = await openListen(page, [{ id: 1001 }], { cast });
			await button(page).click();
		const gone = page.waitForEvent('requestfailed', { predicate: (r) => new URL(r.url()).pathname === STREAM, timeout: 20_000 });
		await page.getByRole('button', { name: 'Cast…' }).click();
		await expect.poll(() => page.evaluate(() => (window as unknown as { prompted: number }).prompted)).toBe(1);
		await gone;
		await expect(page.getByRole('button', { name: 'Cast…' })).toBeEnabled();
		await expect(page.locator('#speaker-panel [role=status]')).toHaveText(said);
		expect(streams.length).toBeGreaterThan(0);
	});
}

test("Safari: its own controls, with the set's stream, opened only by play", async ({ page }) => {
	const streams = await openListen(page, [{ id: 1001 }], { airplay: true });
	await button(page).click();
	const audio = page.locator('#speaker-panel audio');
	await expect(audio).toBeVisible();
	await expect(audio).toHaveAttribute('controls', '');
	await expect(audio).toHaveAttribute('src', /\/api\/v1\/stream\.mp3\?set=1001$/);
	await expect(page.getByRole('button', { name: 'Cast…' })).toHaveCount(0);
	// Nothing read yet. WebKit announces an answer for a source it hasn't asked
	// the server for, so there only the element says so.
	expect(await audio.evaluate((a: HTMLAudioElement) => [a.networkState, a.readyState])).toEqual([1, 0]);
	if (test.info().project.name !== 'webkit') expect(streams).toEqual([]);
	// Played, then paused: a few seconds later the stream is let go, so the
	// next play is live.
	const gone = page.waitForEvent('requestfailed', { predicate: (r) => new URL(r.url()).pathname === STREAM, timeout: 20_000 });
	await audio.evaluate((a: HTMLAudioElement) => ((a.muted = true), a.play()));
	await expect.poll(() => streams.length).toBeGreaterThan(0);
	await audio.evaluate((a: HTMLAudioElement) => a.pause());
	await gone;
	await expect(audio).toHaveAttribute('src', /set=1001$/);
});

for (const width of [375, 1280]) {
	for (const theme of ['light', 'dark'] as const) {
		test(`accessible and no wider than the page: ${width} px, ${theme}`, async ({ page }) => {
			await page.setViewportSize({ width, height: 800 });
			await page.emulateMedia({ colorScheme: theme });
			await openListen(page, [{ id: 1001 }], { cast: 'picked' });
					await button(page).click();
			await expect(page.getByRole('button', { name: 'Copy stream link' })).toBeVisible();
			expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
			expect((await analyze(page)).violations).toEqual([]);
			if (process.env.RA_SHOTS) await page.screenshot({ path: `${process.env.RA_SHOTS}/speaker-${width}-${theme}.png` });
		});
	}
}
