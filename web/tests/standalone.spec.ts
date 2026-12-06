/// <reference types="node" />
// The home-screen app's phone layout (SPEC.md R129, A61; ADR 0075; issue
// #239): from the home screen at a phone's size, Live and Recent calls are
// two screens under a tab row, as in the Android app, with the dock at the
// foot of both; a browser tab, a desktop and an Android browser are the
// site as it was.
//
// From the home screen is emulated as ADR 0071's tests do it, Safari's own
// navigator.standalone (an iPhone), or the display-mode media query (any
// other installed app). Playwright has no display-mode emulation, so for
// that one the page's matchMedia answers it. The made-up archive is the
// fixture's (testing/webfixture): Dispatch North (1001) and Fireground 41
// (1002).
//
// With RA_SHOTS set to a folder, WebKit's run saves the PR's screenshots
// there: standalone light and dark, Live and Recent calls, a replay, and a
// Safari tab and a desktop, unchanged.
import { test, expect, type Browser, type Page } from '@playwright/test';
import { analyze } from './axe.ts';
import { dock, display, stopListening } from './live.ts';

const IPHONE_SAFARI = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_6_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.6 Mobile/15E148 Safari/604.1';
const ANDROID_CHROME = 'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36';
const DESKTOP_CHROME = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
const PHONE = { width: 393, height: 852 };
const VIEWPORT = 'width=device-width, initial-scale=1';

async function shot(page: Page, name: string) {
	const dir = process.env.RA_SHOTS;
	if (dir && test.info().project.name === 'webkit') await page.screenshot({ path: `${dir}/${name}.png` });
}

type How = 'navigator' | 'display-mode' | 'tab';

/** A page as a device's: its user agent and size, from the home screen or in a tab, with the fixture's 1001 and 1002 as its listening set. */
async function device(browser: Browser, baseURL: string | undefined, { ua = IPHONE_SAFARI, how = 'navigator' as How, viewport = PHONE } = {}) {
	const context = await browser.newContext({ baseURL, userAgent: ua, viewport, hasTouch: true });
	await context.addInitScript(
		({ how }) => {
			localStorage.setItem('radioarchive.listening-set', JSON.stringify({ v: 1, talkgroups: [{ id: 1001 }, { id: 1002 }] }));
			if (how === 'navigator') Object.defineProperty(Navigator.prototype, 'standalone', { get: () => true, configurable: true });
			if (how === 'display-mode') {
				const real = window.matchMedia.bind(window);
				window.matchMedia = (q: string) => {
					if (q.replace(/\s/g, '') !== '(display-mode:standalone)') return real(q);
					return { matches: true, media: q, onchange: null, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent: () => false } as unknown as MediaQueryList;
				};
			}
		},
		{ how }
	);
	return (await context.newPage()) as Page;
}

const tabs = (page: Page) => page.getByRole('tablist', { name: 'Screens' });
const tab = (page: Page, name: 'Live' | 'Recent calls') => tabs(page).getByRole('tab', { name, exact: true });
const panel = (page: Page, name: 'Live' | 'Recent calls') => page.getByRole('tabpanel', { name, exact: true });
const rows = (page: Page) => panel(page, 'Recent calls').getByRole('list', { name: 'Recent calls' }).getByRole('listitem');
/** The Listen page's set has loaded: its talkgroups on. */
const liveReady = (page: Page) => expect(page.getByRole('heading', { name: /^Talkgroups on \(/ })).toBeAttached();

/** The screen whose panel the pager shows: the one most in view. */
const inView = (page: Page) =>
	page.evaluate(() => {
		const pager = document.querySelector<HTMLElement>('.pager')!;
		return Math.round(pager.scrollLeft / pager.clientWidth) === 0 ? 'live' : 'recent';
	});

/** Where the dock is: its top and bottom, and the window's height. */
const dockBox = (page: Page) =>
	page.evaluate(() => {
		const r = document.querySelector('section.dock')!.getBoundingClientRect();
		return { top: Math.round(r.top), bottom: Math.round(r.bottom), height: innerHeight };
	});

/** The chosen tab and its screen, and the other one inert. */
async function onScreen(page: Page, name: 'Live' | 'Recent calls') {
	const other = name === 'Live' ? 'Recent calls' : 'Live';
	await expect(tab(page, name)).toHaveAttribute('aria-selected', 'true');
	await expect(tab(page, other)).toHaveAttribute('aria-selected', 'false');
	await expect(tab(page, name)).toHaveAttribute('tabindex', '0');
	await expect(tab(page, other)).toHaveAttribute('tabindex', '-1');
	await expect(panel(page, name)).not.toHaveAttribute('inert');
	await expect(page.locator(`[role="tabpanel"][aria-labelledby="screen-tab-${name === 'Live' ? 'recent' : 'live'}"]`)).toHaveAttribute('inert', '');
	await expect.poll(() => inView(page)).toBe(name === 'Live' ? 'live' : 'recent');
	await expect(page).toHaveURL(name === 'Live' ? /\/(\?.*)?$/ : /\/recent(\?.*)?$/);
}

/** The page in a theme, as the account menu sets it. */
const inTheme = (page: Page, theme: string) => page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);

/** axe at WCAG 2.1 AA in both themes, then back in the one given. */
async function axeBoth(page: Page, what: string, back: string) {
	for (const theme of ['light', 'dark']) {
		await inTheme(page, theme);
		const results = await analyze(page);
		expect(results.violations, `${what}, ${theme}`).toEqual([]);
	}
	await inTheme(page, back);
}

test.describe('from the home screen, on a phone', () => {
	test('opens on Live: the tab row, the dock at the foot, no bottom bar, the safe areas and the status bar', async ({ browser, baseURL }) => {
		const page = await device(browser, baseURL);
		await page.goto('/');
		await liveReady(page);
		await expect(tabs(page)).toBeVisible();
		await onScreen(page, 'Live');
		await expect(panel(page, 'Live').getByRole('region', { name: 'Now playing' })).toBeVisible();
		// The tab names the screen; the page's heading is there for screen readers.
		await expect(panel(page, 'Live').getByRole('heading', { level: 1, name: 'Listen' })).toBeAttached();

		const root = page.locator('html');
		await expect(root).toHaveAttribute('data-standalone', '');
		await expect(root).toHaveAttribute('data-screens', '');
		await expect(page.locator('meta[name="viewport"]')).toHaveAttribute('content', `${VIEWPORT}, viewport-fit=cover`);
		// The status bar is the page's colour, and follows the theme.
		const bg = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
		await expect.poll(async () => page.locator('meta[name="theme-color"]').getAttribute('content')).toBe(await bg());
		await page.evaluate(() => (document.documentElement.dataset.theme = 'dark'));
		const dark = await bg();
		await expect.poll(async () => page.locator('meta[name="theme-color"]').getAttribute('content')).toBe(dark);
		await page.evaluate(() => (document.documentElement.dataset.theme = 'light'));
		await expect.poll(async () => page.locator('meta[name="theme-color"]').getAttribute('content')).not.toBe(dark);
		await page.evaluate(() => delete document.documentElement.dataset.theme);

		// No bottom bar: the dock is at the screen's foot, and the page itself doesn't scroll.
		await expect(page.locator('nav.bottom')).toHaveCount(0);
		const box = await dockBox(page);
		expect(box.bottom).toBe(box.height);
		expect(await page.evaluate(() => document.scrollingElement!.scrollHeight <= innerHeight + 1)).toBe(true);
		// The basket is in the top bar instead.
		await expect(page.getByRole('banner').getByRole('link', { name: 'Basket' })).toBeVisible();

		// App-like: no tap highlight, no rubber band, controls not selected as text; call details are.
		const styles = await page.evaluate(() => {
			const html = getComputedStyle(document.documentElement);
			const tabStyle = getComputedStyle(document.querySelector('[role="tab"]')!);
			const start = getComputedStyle(document.querySelector('section.dock button')!);
			const details = getComputedStyle(document.querySelector('[role="tabpanel"] p, [role="tabpanel"] h2')!);
			return {
				tap: html.getPropertyValue('-webkit-tap-highlight-color'),
				overscroll: html.overscrollBehaviorY,
				tab: tabStyle.userSelect || tabStyle.getPropertyValue('-webkit-user-select'),
				start: start.userSelect || start.getPropertyValue('-webkit-user-select'),
				details: details.userSelect || details.getPropertyValue('-webkit-user-select')
			};
		});
		if (styles.tap) expect(styles.tap).toMatch(/rgba\(0, 0, 0, 0\)|transparent/);
		expect(styles.overscroll).toBe('none');
		expect(styles.tab).toBe('none');
		expect(styles.start).toBe('none');
		expect(styles.details).not.toBe('none');
		await page.context().close();
	});

	test('the tabs: pressed, by the keyboard, and Back from Recent calls returns to Live; Recent calls keeps its filters', async ({ browser, baseURL }) => {
		const page = await device(browser, baseURL);
		await page.goto('/');
		await liveReady(page);
		await tab(page, 'Recent calls').click();
		await onScreen(page, 'Recent calls');
		await expect(rows(page).first()).toBeVisible();
		await expect(page).toHaveTitle('Recent calls · RadioArchive');
		// Back returns to Live, as on Android.
		await page.goBack();
		await onScreen(page, 'Live');
		await expect(page).toHaveTitle('Live · RadioArchive');

		// The keyboard: the arrows choose as they move, Home and End go to the ends.
		await tab(page, 'Live').focus();
		await page.keyboard.press('ArrowRight');
		await onScreen(page, 'Recent calls');
		await expect(tab(page, 'Recent calls')).toBeFocused();
		await page.keyboard.press('ArrowRight');
		await onScreen(page, 'Live');
		await expect(tab(page, 'Live')).toBeFocused();
		await page.keyboard.press('End');
		await onScreen(page, 'Recent calls');
		await page.keyboard.press('Home');
		await onScreen(page, 'Live');

		// Recent calls with a filter: Live and back keeps it.
		await page.goto('/recent?order=oldest');
		await onScreen(page, 'Recent calls');
		await expect(rows(page).first()).toBeVisible();
		const first = await rows(page).first().getAttribute('data-call-id');
		await tab(page, 'Live').click();
		await onScreen(page, 'Live');
		await tab(page, 'Recent calls').click();
		await onScreen(page, 'Recent calls');
		await expect(page).toHaveURL(/\/recent\?order=oldest$/);
		await expect(rows(page).first()).toHaveAttribute('data-call-id', first!);
		await page.context().close();
	});

	test('a swipe moves between the screens, and each keeps its place', async ({ browser, baseURL }) => {
		const page = await device(browser, baseURL);
		await page.goto('/');
		await liveReady(page);
		const pager = page.locator('.pager');
		const box = (await pager.boundingBox())!;
		// A sideways scroll of the pager, as a swipe is: it snaps to Recent calls.
		await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
		await page.mouse.wheel(box.width * 0.7, 0);
		await onScreen(page, 'Recent calls');
		await expect(rows(page).first()).toBeVisible();
		// Recent calls scrolled down, then Live and back: still scrolled.
		await panel(page, 'Recent calls').evaluate((el) => (el.scrollTop = 300));
		await page.mouse.wheel(-box.width * 0.7, 0);
		await onScreen(page, 'Live');
		await page.mouse.wheel(box.width * 0.7, 0);
		await onScreen(page, 'Recent calls');
		expect(await panel(page, 'Recent calls').evaluate((el) => el.scrollTop)).toBe(300);
		await page.context().close();
	});

	test('start and stop listening from either screen; the dock stays put across a swipe', async ({ browser, baseURL }) => {
		const page = await device(browser, baseURL);
		await page.goto('/');
		await liveReady(page);
		const before = await dockBox(page);
		await dock(page).getByRole('button', { name: 'Start listening' }).click();
		await expect(panel(page, 'Live').getByRole('region', { name: 'Now playing' })).toHaveAttribute('data-state', 'waiting', { timeout: 15_000 });
		await expect(dock(page).getByRole('button', { name: 'Pause' })).toBeVisible();
		await tab(page, 'Recent calls').click();
		await onScreen(page, 'Recent calls');
		// The slim line on Recent calls while listening; the dock where it was.
		await expect(panel(page, 'Recent calls').getByRole('region', { name: 'Now playing' })).toHaveAttribute('data-variant', 'slim');
		const listening = await dockBox(page);
		expect(listening.bottom).toBe(before.bottom);
		await tab(page, 'Live').click();
		await onScreen(page, 'Live');
		expect((await dockBox(page)).top).toBe(listening.top);
		await stopListening(page);
		await expect(dock(page).getByRole('button', { name: 'Start listening' })).toBeVisible();
		await expect(display(page)).toHaveAttribute('data-state', 'idle');
		await page.context().close();
	});

	for (const theme of ['light', 'dark'] as const)
		test(`${theme}: a replay shows the replay bar above the dock on both screens; axe passes on both`, async ({ browser, baseURL }) => {
			const page = await device(browser, baseURL);
			await page.goto('/');
			await liveReady(page);
			await inTheme(page, theme);
			await axeBoth(page, 'Live', theme);
			await shot(page, `standalone-live-${theme}`);
			await tab(page, 'Recent calls').click();
			await onScreen(page, 'Recent calls');
			const row = rows(page).filter({ has: page.getByRole('button', { name: /^Play: Dispatch North/ }) }).first();
			await expect(row).toBeVisible();
			await shot(page, `standalone-recent-${theme}`);
			await axeBoth(page, 'Recent calls', theme);
			// Play from here on the list's last call, so the replay runs on
			// through the calls after it while the checks below take their time.
			const last = rows(page).filter({ has: page.getByRole('button', { name: /^Play: Dispatch North/ }) }).last();
			await last.getByRole('button', { name: /^More actions: / }).click();
			await last.getByRole('button', { name: /^Play from here: / }).click();
			const replay = dock(page).locator('.replay');
			await expect(replay).toBeVisible({ timeout: 15_000 });
			await expect(replay).toContainText('Replaying');
			// The replay bar sits above the dock's own controls, all at the screen's foot.
			const bar = (await replay.boundingBox())!;
			const start = (await dock(page).getByRole('button', { name: 'Start listening' }).boundingBox())!;
			expect(bar.y + bar.height).toBeLessThanOrEqual(start.y + 1);
			const box = await dockBox(page);
			expect(box.bottom).toBe(box.height);
			await shot(page, `standalone-replay-${theme}`);
			await axeBoth(page, 'Recent calls, replaying', theme);
			// On Live too, unmoved.
			await tab(page, 'Live').click();
			await onScreen(page, 'Live');
			await expect(replay).toBeVisible();
			expect(((await replay.boundingBox())!).y).toBe(bar.y);
			await axeBoth(page, 'Live, replaying', theme);
			await dock(page).getByRole('button', { name: 'Stop replay' }).click();
			await expect(replay).toHaveCount(0);
			await page.context().close();
		});

	test("another installed app's display mode gets the screens too (display-mode: standalone)", async ({ browser, baseURL }) => {
		const page = await device(browser, baseURL, { ua: ANDROID_CHROME, how: 'display-mode', viewport: { width: 412, height: 915 } });
		await page.goto('/');
		await liveReady(page);
		await expect(page.locator('html')).toHaveAttribute('data-standalone', '');
		await onScreen(page, 'Live');
		await page.context().close();
	});

	test("the other pages are the site's, with the bottom bar back", async ({ browser, baseURL }) => {
		const page = await device(browser, baseURL);
		await page.goto('/');
		await liveReady(page);
		await page.getByRole('banner').getByRole('link', { name: 'Basket' }).click();
		await expect(page).toHaveURL(/\/basket$/);
		await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
		await expect(tabs(page)).toHaveCount(0);
		await expect(page.locator('html')).not.toHaveAttribute('data-screens');
		await expect(page.locator('nav.bottom')).toBeVisible();
		// Its Listen is Live again.
		await page.locator('nav.bottom').getByRole('link', { name: 'Listen' }).click();
		await onScreen(page, 'Live');
		await page.context().close();
	});

	test("a desktop's installed app keeps the site's layout", async ({ browser, baseURL }) => {
		const page = await device(browser, baseURL, { ua: ANDROID_CHROME, how: 'display-mode', viewport: { width: 1280, height: 800 } });
		await page.goto('/');
		await liveReady(page);
		await expect(page.locator('html')).toHaveAttribute('data-standalone', '');
		await expect(tabs(page)).toHaveCount(0);
		await expect(page.getByRole('heading', { level: 1, name: 'Listen' })).toBeVisible();
		await page.context().close();
	});
});

test.describe('in a browser: unchanged', () => {
	const cases = [
		{ name: "an iPhone's Safari tab", ua: IPHONE_SAFARI, viewport: PHONE, phone: true, file: 'safari-tab' },
		{ name: "an Android phone's Chrome", ua: ANDROID_CHROME, viewport: { width: 412, height: 915 }, phone: true, file: '' },
		{ name: 'a desktop', ua: DESKTOP_CHROME, viewport: { width: 1280, height: 800 }, phone: false, file: 'desktop' }
	];
	for (const c of cases)
		test(`${c.name}: no screens, no tab row, the site's frame, viewport and styles`, async ({ browser, baseURL }) => {
			const page = await device(browser, baseURL, { ua: c.ua, how: 'tab', viewport: c.viewport });
			for (const path of ['/', '/recent']) {
				await page.goto(path);
				if (path === '/') await liveReady(page);
				else await expect(page.getByRole('list', { name: 'Recent calls' }).getByRole('listitem').first()).toBeVisible();
				const root = page.locator('html');
				await expect(root).not.toHaveAttribute('data-standalone');
				await expect(root).not.toHaveAttribute('data-screens');
				await expect(page.locator('meta[name="viewport"]')).toHaveAttribute('content', VIEWPORT);
				await expect(page.locator('meta[name="theme-color"]')).toHaveCount(0);
				await expect(page.getByRole('tablist')).toHaveCount(0);
				await expect(page.getByRole('tabpanel')).toHaveCount(0);
				await expect(page.locator('.screens')).toHaveCount(0);
				// The page's heading shows, in main, and the page scrolls as a document.
				await expect(page.locator('main > h1')).toBeVisible();
				await expect(page.getByRole('banner').getByRole('link', { name: 'Basket' })).toHaveCount(0);
				if (c.phone) {
					// The bottom bar, with the dock just above it.
					await expect(page.locator('nav.bottom')).toBeVisible();
					const [dockBottom, barTop] = await page.evaluate(() => [
						Math.round(document.querySelector('section.dock')!.getBoundingClientRect().bottom),
						Math.round(document.querySelector('nav.bottom')!.getBoundingClientRect().top)
					]);
					expect(Math.abs(dockBottom - barTop)).toBeLessThanOrEqual(1);
				} else {
					await expect(page.locator('nav.side')).toBeVisible();
				}
				const s = await page.evaluate(() => {
					const html = getComputedStyle(document.documentElement);
					const b = getComputedStyle(document.querySelector('section.dock button')!);
					return { overscroll: html.overscrollBehaviorY, overflow: html.overflowY, select: b.userSelect || b.getPropertyValue('-webkit-user-select'), position: getComputedStyle(document.querySelector('section.dock')!).position };
				});
				expect(s.overscroll).toBe('auto');
				expect(s.overflow).not.toBe('hidden');
				expect(s.select).not.toBe('none');
				expect(s.position).toBe(c.phone ? 'fixed' : 'sticky');
				if (c.file) await shot(page, `${c.file}-${path === '/' ? 'listen' : 'recent'}`);
			}
			await page.context().close();
		});
});

test('launch images: each link loads a PNG of its device size, in the theme its media says', async ({ page }) => {
	await page.goto('/recent');
	const links = await page.locator('link[rel="apple-touch-startup-image"]').evaluateAll((els) => els.map((e) => ({ href: e.getAttribute('href')!, media: e.getAttribute('media')! })));
	expect(links.length).toBe(20);
	const bg = await page.evaluate(() => {
		const read = (t: string) => {
			document.documentElement.dataset.theme = t;
			return getComputedStyle(document.body).backgroundColor;
		};
		const out = { light: read('light'), dark: read('dark') };
		delete document.documentElement.dataset.theme;
		return out;
	});
	for (const l of links) {
		const w = Number(l.media.match(/device-width: (\d+)px/)![1]);
		const h = Number(l.media.match(/device-height: (\d+)px/)![1]);
		const r = Number(l.media.match(/device-pixel-ratio: (\d+)/)![1]);
		const scheme = l.media.match(/prefers-color-scheme: (light|dark)/)![1] as 'light' | 'dark';
		expect(l.media).toContain('orientation: portrait');
		expect(l.href).toBe(`/launch/${w * r}x${h * r}-${scheme}.png`);
		// Drawn in the page: its size, and its corner in the theme's background.
		const got = await page.evaluate(async (href) => {
			const img = new Image();
			img.src = href;
			await img.decode();
			const c = document.createElement('canvas');
			c.width = 1;
			c.height = 1;
			const g = c.getContext('2d')!;
			g.drawImage(img, 0, 0);
			const [r, gr, b] = g.getImageData(0, 0, 1, 1).data;
			return { w: img.naturalWidth, h: img.naturalHeight, corner: `rgb(${r}, ${gr}, ${b})` };
		}, l.href);
		expect(got, l.href).toEqual({ w: w * r, h: h * r, corner: bg[scheme] });
	}
	// Both schemes for every size.
	expect(new Set(links.map((l) => l.href.replace(/-(light|dark)\.png$/, ''))).size).toBe(10);
});
