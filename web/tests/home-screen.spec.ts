/// <reference types="node" />
// The home-screen app (SPEC.md R127; ADR 0071, issue #201): the manifest
// and icons, the install hint in Safari on an iPhone or iPad, Resume
// listening after iOS has closed the app, and the lock screen's controls
// where an <audio> element carries the audio.
//
// An iPhone is its user agent here, in every browser: what changes on an
// iPhone is chosen by the user agent (and, for the hint, whether the page
// runs from the home screen), not by the engine. Playwright's WebKit isn't
// iOS, so iOS's own behaviour (background playback, the lock screen) waits
// for a real iPhone.
//
// With RA_SHOTS set to a folder, it saves desktop and phone screenshots of
// the install hint and Resume listening there.
import { test, expect, type Browser, type Page } from '@playwright/test';
import { analyze } from './axe.ts';
import { dock, display, heard, listen, playedFrom, seconds, sendCalls, stopListening, waiting } from './live.ts';

const IPHONE_SAFARI = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_6_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.6 Mobile/15E148 Safari/604.1';
const IPHONE_CHROME = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_6_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0.6778.73 Mobile/15E148 Safari/604.1';
const HINT = 'Add RadioArchive to your Home Screen: Share → Add to Home Screen';

async function shot(page: Page, name: string) {
	const dir = process.env.RA_SHOTS;
	if (dir && test.info().project.name === 'webkit') await page.screenshot({ path: `${dir}/${name}.png` });
}

/** A PNG's width and height, from its header. */
function pngSize(b: Buffer): [number, number] {
	expect(b.subarray(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])), 'a PNG').toBe(true);
	return [b.readUInt32BE(16), b.readUInt32BE(20)];
}

/** A context as a device's, its listening set the fixture's 1001 and 1002 (made-up talkgroups) unless one is kept. */
async function device(browser: Browser, baseURL: string | undefined, userAgent: string, viewport: { width: number; height: number }) {
	const context = await browser.newContext({ baseURL, userAgent, viewport });
	await context.addInitScript(() => {
		try {
			if (!localStorage.getItem('radioarchive.listening-set')) localStorage.setItem('radioarchive.listening-set', JSON.stringify({ v: 1, talkgroups: [{ id: 1001 }, { id: 1002 }] }));
		} catch {
			// Storage switched off (a test of that).
		}
	});
	return context;
}

/** A page as an iPhone's, in this test's browser: its user agent, a phone's size, and from the home screen when standalone. */
async function phone(browser: Browser, baseURL: string | undefined, { ua = IPHONE_SAFARI, standalone = false, width = 393 } = {}) {
	const context = await device(browser, baseURL, ua, { width, height: 852 });
	if (standalone) await context.addInitScript(() => Object.defineProperty(Navigator.prototype, 'standalone', { get: () => true, configurable: true }));
	return context;
}

/** The page has loaded: the dock offers to start. */
const ready = (page: Page) => expect(dock(page).getByRole('button', { name: /^(Start|Resume) listening$/ })).toBeVisible();

test.describe('the manifest and icons', () => {
	test('every page links the manifest, with credentials, and the iPhone tags; the manifest is valid and its icons load', async ({ page, request }) => {
		await page.goto('/recent');
		await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
		const manifest = page.locator('link[rel="manifest"]');
		await expect(manifest).toHaveCount(1);
		await expect(manifest).toHaveAttribute('href', '/manifest.webmanifest');
		// A sign-in gate in front lets it through as it does the page (#201).
		await expect(manifest).toHaveAttribute('crossorigin', 'use-credentials');
		await expect(page.locator('link[rel="apple-touch-icon"]')).toHaveAttribute('href', /^(https?:\/\/[^/]+)?\/apple-touch-icon\.png$/);
		for (const [name, content] of [
			['apple-mobile-web-app-capable', 'yes'],
			['mobile-web-app-capable', 'yes'],
			['apple-mobile-web-app-title', 'RadioArchive'],
			['apple-mobile-web-app-status-bar-style', 'default']
		])
			await expect(page.locator(`meta[name="${name}"]`)).toHaveAttribute('content', content);

		const r = await request.get('/manifest.webmanifest');
		expect(r.status()).toBe(200);
		expect(r.headers()['content-type']).toBe('application/manifest+json');
		const m = await r.json();
		expect(m).toMatchObject({ name: 'RadioArchive', short_name: 'RadioArchive', start_url: '/', scope: '/', display: 'standalone' });
		// ArchiveUx's Harbour tokens, light: --bg and --accent.
		expect(m.background_color).toBe('#f6f8f7');
		expect(m.theme_color).toBe('#1b6a46');
		const sizes: Record<string, string> = {};
		for (const i of m.icons as { src: string; sizes: string; type: string; purpose: string }[]) {
			const icon = await request.get(i.src);
			expect(icon.status(), i.src).toBe(200);
			expect(icon.headers()['content-type'], i.src).toBe('image/png');
			const [w, h] = pngSize(await icon.body());
			expect(`${w}x${h}`, i.src).toBe(i.sizes);
			sizes[`${i.sizes} ${i.purpose}`] = i.src;
		}
		expect(Object.keys(sizes).sort()).toEqual(['180x180 any', '192x192 any', '512x512 any', '512x512 maskable']);
		const apple = await request.get('/apple-touch-icon.png');
		expect(pngSize(await apple.body())).toEqual([180, 180]);
		// No service worker: no offline, no notifications (#201, decision 6).
		expect(await page.evaluate(() => navigator.serviceWorker?.controller ?? null)).toBeNull();
	});
});

test.describe('the install hint', () => {
	test('Safari on an iPhone, in a tab: shown once until dismissed, then never again; axe passes', async ({ browser, baseURL }) => {
		const context = await phone(browser, baseURL);
		const page = await context.newPage();
		await page.goto('/');
		const hint = page.locator('[data-install-hint]');
		await expect(hint).toHaveText(HINT);
		// Calm: one compact line, not a dialog.
		await expect(page.getByRole('dialog')).toHaveCount(0);
		expect((await hint.boundingBox())!.height).toBeLessThan(80);
		for (const theme of ['light', 'dark']) {
			await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);
			expect((await analyze(page)).violations, theme).toEqual([]);
		}
		await page.evaluate(() => (document.documentElement.dataset.theme = 'light'));
		await shot(page, 'install-hint-phone');
		// On every page until dismissed.
		await page.goto('/recent');
		await expect(hint).toBeVisible();
		await page.getByRole('button', { name: `Dismiss: ${HINT}` }).click();
		await expect(hint).toHaveCount(0);
		await page.reload();
		await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
		await expect(hint).toHaveCount(0);
		await page.goto('/');
		await expect(page.getByRole('heading', { name: /^Talkgroups on \(/ })).toBeVisible();
		await expect(hint).toHaveCount(0);
		await context.close();
	});

	test('an iPad asking for desktop sites (a Mac with touch) gets the hint; screenshots at a desktop width', async ({ browser, baseURL }) => {
		const ua = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.6 Safari/605.1.15';
		const context = await device(browser, baseURL, ua, { width: 1280, height: 900 });
		await context.addInitScript(() => Object.defineProperty(Navigator.prototype, 'maxTouchPoints', { get: () => 5, configurable: true }));
		const page = await context.newPage();
		await page.goto('/');
		await expect(page.locator('[data-install-hint]')).toHaveText(HINT);
		await shot(page, 'install-hint-desktop');
		await context.close();
	});

	test('never from the home screen, in another browser on an iPhone, on a Mac, or on a desktop', async ({ browser, baseURL }) => {
		const cases: [string, Parameters<typeof phone>[2]][] = [
			['installed', { standalone: true }],
			['Chrome on an iPhone', { ua: IPHONE_CHROME }],
			['Safari on a Mac', { ua: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.6 Safari/605.1.15' }],
			['Chrome on Android', { ua: 'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36' }]
		];
		for (const [what, opts] of cases) {
			const context = await phone(browser, baseURL, opts);
			const page = await context.newPage();
			await page.goto('/');
			await ready(page);
			await expect(page.locator('[data-install-hint]'), what).toHaveCount(0);
			await context.close();
		}
	});

	test('with storage switched off the hint still shows and still goes when dismissed', async ({ browser, baseURL }) => {
		const context = await phone(browser, baseURL);
		await context.addInitScript(() =>
			Object.defineProperty(window, 'localStorage', {
				get() {
					throw new DOMException('denied', 'SecurityError');
				}
			})
		);
		const page = await context.newPage();
		await page.goto('/recent');
		const hint = page.locator('[data-install-hint]');
		await expect(hint).toBeVisible();
		await page.getByRole('button', { name: `Dismiss: ${HINT}` }).click();
		await expect(hint).toHaveCount(0);
		await context.close();
	});
});

test.describe('Resume listening', () => {
	test('on an iPhone, live listening when the page went away offers Resume listening; one tap starts live; Stop clears it', async ({ browser, baseURL }) => {
		const context = await phone(browser, baseURL, { standalone: true });
		const page = await context.newPage();
		await listen(page);
		await expect(page.locator('audio[data-radioarchive-output="live"]')).toHaveCount(1);
		// iOS closes the app: the page goes, and opens again.
		await page.reload();
		const resume = dock(page).getByRole('button', { name: 'Resume listening' });
		await expect(resume).toBeVisible();
		await expect(dock(page)).toContainText('You were listening when the app closed.');
		await expect(dock(page).getByRole('button', { name: 'Start listening' })).toHaveCount(0);
		for (const theme of ['light', 'dark']) {
			await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);
			expect((await analyze(page)).violations, theme).toEqual([]);
		}
		await page.evaluate(() => (document.documentElement.dataset.theme = 'light'));
		await shot(page, 'resume-listening-phone');
		await resume.click();
		await waiting(page);
		// Stop listening, by the listener: nothing to resume.
		await stopListening(page);
		await page.reload();
		await expect(dock(page).getByRole('button', { name: 'Start listening' })).toBeVisible();
		await expect(dock(page).getByRole('button', { name: 'Resume listening' })).toHaveCount(0);
		await context.close();
	});

	test('a note older than 12 hours, or a broken one, offers nothing; screenshot at a desktop width', async ({ browser, baseURL }) => {
		const context = await device(browser, baseURL, IPHONE_SAFARI, { width: 1280, height: 900 });
		const page = await context.newPage();
		await page.goto('/');
		await expect(page.getByRole('heading', { name: /^Talkgroups on \(/ })).toBeVisible();
		for (const [kept, offered] of [
			[{ v: 1, at: Date.now() - 13 * 3600_000 }, false],
			['not json', false],
			[{ v: 1, at: Date.now() - 11 * 3600_000 }, true]
		] as const) {
			await page.evaluate((k) => localStorage.setItem('radioarchive.was-listening', typeof k === 'string' ? k : JSON.stringify(k)), kept);
			await page.reload();
			await expect(dock(page).getByRole('button', { name: offered ? 'Resume listening' : 'Start listening' }), JSON.stringify(kept)).toBeVisible();
		}
		await shot(page, 'resume-listening-desktop');
		await context.close();
	});

	test('on a desktop nothing changes: a reload while listening offers Start listening', async ({ page }) => {
		await listen(page);
		// The audio goes straight to the speakers here: no element.
		await expect(page.locator('audio[data-radioarchive-output]')).toHaveCount(0);
		await page.reload();
		await expect(dock(page).getByRole('button', { name: 'Start listening' })).toBeVisible();
		expect(await page.evaluate(() => localStorage.getItem('radioarchive.was-listening'))).toBeNull();
	});
});

/** Keeps the Media Session's handlers as the page sets them, so the test can press them. */
async function keepHandlers(page: Page) {
	await page.addInitScript(() => {
		const kept: Record<string, ((d: object) => void) | null> = {};
		(window as unknown as { handlers: typeof kept }).handlers = kept;
		const ms = navigator.mediaSession;
		if (!ms) return;
		const set = ms.setActionHandler.bind(ms);
		ms.setActionHandler = (action: MediaSessionAction, h: MediaSessionActionHandler | null) => {
			kept[action] = h as ((d: object) => void) | null;
			set(action, h);
		};
	});
}
const press = (page: Page, action: string) =>
	page.evaluate((a) => (window as unknown as { handlers: Record<string, ((d: object) => void) | null> }).handlers[a]!({ action: a }), action);
const element = (page: Page) => page.locator('audio[data-radioarchive-output="live"]');
const elementPaused = (page: Page) => element(page).evaluate((el) => (el as HTMLAudioElement).paused);

test.describe('the lock screen', () => {
	test.beforeEach(async ({ page }) => {
		test.skip(!(await page.evaluate(() => 'mediaSession' in navigator)), 'this browser has no Media Session');
	});

	test('on an iPhone: play, pause and next are set and Previous is not; pause and play pause and play the carrying element and the player', async ({ browser, baseURL }) => {
		const context = await phone(browser, baseURL, { standalone: true });
		const page = await context.newPage();
		await keepHandlers(page);
		await listen(page);
		const handlers = await page.evaluate(() => Object.fromEntries(Object.entries((window as unknown as { handlers: Record<string, unknown> }).handlers).map(([k, v]) => [k, typeof v])));
		expect(handlers).toEqual({ play: 'function', pause: 'function', nexttrack: 'function', previoustrack: 'object' });
		await expect(element(page)).toHaveCount(1);
		expect(await elementPaused(page)).toBe(false);
		expect(await page.evaluate(() => navigator.mediaSession.metadata?.title)).toBe('Listening live');

		await press(page, 'pause');
		await expect(dock(page).locator('.player')).toHaveAttribute('data-paused', 'yes');
		expect(await elementPaused(page)).toBe(true);
		expect(await page.evaluate(() => navigator.mediaSession.playbackState)).toBe('paused');

		await press(page, 'play');
		await expect(dock(page).locator('.player')).toHaveAttribute('data-paused', 'no');
		await expect.poll(() => elementPaused(page)).toBe(false);
		expect(await page.evaluate(() => navigator.mediaSession.playbackState)).toBe('playing');

		// The dock's own Pause does the same.
		await dock(page).getByRole('button', { name: 'Pause' }).click();
		expect(await elementPaused(page)).toBe(true);
		await dock(page).getByRole('button', { name: 'Resume' }).click();
		await expect.poll(() => elementPaused(page)).toBe(false);

		await stopListening(page);
		await expect(element(page)).toHaveCount(0);
		await context.close();
	});

	test('on a desktop the Media Session is left alone', async ({ page }) => {
		await keepHandlers(page);
		await listen(page);
		expect(await page.evaluate(() => Object.keys((window as unknown as { handlers: object }).handlers))).toEqual([]);
	});

	test('@live on an iPhone: next skips the call playing, as Skip does, and the lock screen names it with its picture', async ({ browser, baseURL }) => {
		test.setTimeout(90_000);
		const context = await phone(browser, baseURL, { standalone: true });
		const page = await context.newPage();
		await keepHandlers(page);
		await listen(page);
		const sending = sendCalls([{ unit: 5001, atMs: 200, pcm: seconds(6) }]);
		await expect(display(page).locator('.name')).toHaveText('Dispatch North', { timeout: 15_000 });
		await expect
			.poll(() =>
				page.evaluate(() => {
					const m = navigator.mediaSession.metadata;
					return m ? { title: m.title, artist: m.artist, album: m.album, art: m.artwork.length } : null;
				})
			)
			.toEqual({ title: 'Dispatch North', artist: 'TG DISP N, Engine 1', album: 'RadioArchive', art: 1 });
		const call = (await heard(page)).first.find((f) => f.unit === 5001)!;
		await press(page, 'nexttrack');
		await expect.poll(async () => (await heard(page)).ended.find((e) => e.call_id === call.call_id)?.how).toBe('skipped');
		await waiting(page);
		await sending;
		await context.close();
	});
});

test.describe('the audio path', () => {
	test('@live on an iPhone the live player plays through the element; a refused play() falls back to the speakers', async ({ browser, baseURL }) => {
		test.setTimeout(90_000);
		const context = await phone(browser, baseURL);
		const page = await context.newPage();
		await page.addInitScript(() => {
			const outputs: object[] = [];
			(window as unknown as { outputs: object[] }).outputs = outputs;
			addEventListener('radioarchive:output', (e) => outputs.push((e as CustomEvent).detail));
		});
		await listen(page);
		expect(await page.evaluate(() => (window as unknown as { outputs: object[] }).outputs)).toEqual([{ player: 'live', wanted: 'routed', path: 'routed' }]);
		await sendCalls([{ unit: 5008, atMs: 200, pcm: seconds(1) }]);
		const { played } = await playedFrom(page, 5008);
		expect(played.peak).toBeGreaterThan(0.05);
		await stopListening(page);

		// The element's play() refused, as a browser that won't autoplay it
		// would: straight to the speakers, as before, and the call plays.
		await page.evaluate(() => {
			HTMLMediaElement.prototype.play = () => Promise.reject(new DOMException('refused', 'NotAllowedError'));
		});
		await dock(page).getByRole('button', { name: 'Start listening' }).click();
		await waiting(page);
		await expect.poll(() => page.evaluate(() => (window as unknown as { outputs: object[] }).outputs.at(-1))).toEqual({ player: 'live', wanted: 'routed', path: 'direct', reason: 'refused' });
		await expect(element(page)).toHaveCount(0);
		await sendCalls([{ unit: 5009, atMs: 200, pcm: seconds(1) }]);
		const again = await playedFrom(page, 5009);
		expect(again.played.peak).toBeGreaterThan(0.05);
		await context.close();
	});
});
