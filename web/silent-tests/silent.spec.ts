/// <reference types="node" />
// The silent sign-in check (SPEC.md R103, A34's first half; ADR 0066) in a
// real browser, against the sign-in stack's Authentik, with the API beside
// PagerArchive (PAGERARCHIVE_URL set: scripts/ci/e2e-signin.sh). A browser
// session's first page hops to Authentik with prompt=none once: signed in
// there, the listener comes back signed in; not, signed out, never asked.
// Either way the address comes back whole, and listening isn't held up.
import { test, expect, type APIRequestContext, type BrowserContext, type Page } from '@playwright/test';
import { address, answer, mail, passwordOf } from '../signin-tests/authentik.ts';

/** The silent hops a browser makes, and Authentik sign-in pages it's shown. */
function watch(context: BrowserContext) {
	const seen = { hops: 0, asked: 0 };
	context.on('request', (r) => {
		const u = new URL(r.url());
		if (u.pathname === '/auth/signin' && u.searchParams.get('silent') === '1') seen.hops++;
		if (r.isNavigationRequest() && u.pathname.startsWith('/if/flow/radioarchive-authentication')) seen.asked++;
	});
	return seen;
}

const menu = (page: Page) => page.getByRole('button', { name: /^Account menu/ });

/** Back in the radio, on its own page, with the listening set shown. */
async function settled(page: Page, baseURL: string, path = '/') {
	await page.waitForURL((u) => u.origin === new URL(baseURL).origin && u.pathname === path, { timeout: 60_000 });
	await expect(page.getByRole('heading', { level: 2, name: 'Your listening set' })).toBeVisible({ timeout: 30_000 });
}

/** Signs up from the account menu, as a listener would. */
async function signUp(page: Page, request: APIRequestContext, baseURL: string, email: string) {
	await menu(page).click();
	await page.getByRole('link', { name: 'Sign in' }).click();
	await page.getByRole('link', { name: /Sign up/ }).click();
	const since = new Date(Date.now() - 2000);
	await answer(page, { email, name: 'Made Up Listener', password: passwordOf(email), password_repeat: passwordOf(email) });
	const code = /\b\d{6}\b/.exec(await mail(request, email, since))?.[0];
	expect(code, 'a code in the email').toBeTruthy();
	await answer(page, { code: code! });
	await page.waitForURL((u) => u.origin === new URL(baseURL).origin && !u.pathname.startsWith('/auth/'), { timeout: 60_000 });
	await expect(menu(page)).not.toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
}

const savedIDs = (page: Page) =>
	page.evaluate(() => (JSON.parse(localStorage.getItem('radioarchive.listening-set') ?? '{"talkgroups":[]}').talkgroups as { id: number }[]).map((e) => e.id));

test('a fresh browser: one hop, back signed out with no prompt, and listening works; no second hop that session', async ({ browser, baseURL }) => {
	const context = await browser.newContext();
	const seen = watch(context);
	const page = await context.newPage();
	await page.goto('/');
	await settled(page, baseURL!);
	await expect(menu(page)).toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
	await expect(page.getByRole('button', { name: 'Start listening' })).toBeEnabled();
	expect(new URL(page.url()).search, 'no failure notice in the address').toBe('');
	expect(seen).toEqual({ hops: 1, asked: 0 });

	// The browser session's other pages, and a reload, never hop again.
	await page.goto('/recent');
	await page.reload();
	await page.goto('/');
	await settled(page, baseURL!);
	expect(seen.hops).toBe(1);
	await context.close();
});

test('signed in at Authentik, a fireground link signs in on the hop and adds its channel once', async ({ browser, request, baseURL }) => {
	const context = await browser.newContext();
	const seen = watch(context);
	const page = await context.newPage();
	await page.goto('/');
	await settled(page, baseURL!);
	await signUp(page, request, baseURL!, address('silent'));

	// A new browser session for the radio alone: its own cookies gone,
	// Authentik's kept, as after closing the browser with Authentik
	// remembering the listener (or PagerArchive having just signed them in).
	await context.clearCookies({ name: 'ra_session' });
	await context.clearCookies({ name: 'ra_silent' });
	seen.hops = 0;
	seen.asked = 0;
	await page.goto('/?fireground=41');
	await settled(page, baseURL!);
	await expect(menu(page)).not.toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
	await expect(page.getByText('Fireground 41 is added to your listening set.')).toBeVisible();
	expect(seen).toEqual({ hops: 1, asked: 0 });
	await expect.poll(() => savedIDs(page)).toEqual([1002]);
	await expect(page.getByRole('button', { name: 'Start listening' })).toBeEnabled();
	await context.close();
});

test('no Authentik session: a fireground link survives the hop, signed out, and still adds its channel', async ({ browser, baseURL }) => {
	const context = await browser.newContext();
	const seen = watch(context);
	const page = await context.newPage();
	await page.goto('/?fireground=41');
	await settled(page, baseURL!);
	await expect(page.getByText('Fireground 41 is added to your listening set.')).toBeVisible();
	await expect(menu(page)).toHaveAccessibleName('Account menu, signed out');
	expect(seen).toEqual({ hops: 1, asked: 0 });
	expect(await savedIDs(page)).toEqual([1002]);
	await context.close();
});

test("cookies blocked for the radio's page: no hop, no loop, and the page works", async ({ browser, baseURL }) => {
	const context = await browser.newContext();
	// The browser drops the marker the page writes, as one blocking the
	// site's cookies does.
	await context.addInitScript(() => {
		const d = Object.getOwnPropertyDescriptor(Document.prototype, 'cookie')!;
		Object.defineProperty(Document.prototype, 'cookie', {
			configurable: true,
			get() {
				return d.get!.call(this);
			},
			set(v: string) {
				if (!String(v).startsWith('ra_silent=')) d.set!.call(this, v);
			}
		});
	});
	const seen = watch(context);
	const page = await context.newPage();
	await page.goto('/?fireground=41');
	await settled(page, baseURL!);
	await expect(page.getByText('Fireground 41 is added to your listening set.')).toBeVisible();
	await page.reload();
	await settled(page, baseURL!);
	await page.waitForTimeout(1000);
	expect(seen.hops).toBe(0);
	await expect(menu(page)).toHaveAccessibleName('Account menu, signed out');
	await context.close();
});
