/// <reference types="node" />
// A69 (SPEC.md R137; ADR 0079): beside PagerArchive, the account menu's
// Passkeys section, linking to the shared sign-in's pages for adding a
// passkey (coming back to the page it was opened from) and for listing and
// removing them; and nobody else sees it.
//
// The account with passkeys is the test's own (the combined deployment's
// answer, as internal/account's tests check the server gives it), since
// the combined test binary has no sign-in. The standalone half signs in
// for real, through the made-up Authentik, from the root URL.
import { test, expect, type Page } from '@playwright/test';
import { axe, inLook, looks, saveLook, shot, signIn, themes, widths } from './admin.ts';
import { passkeyAddFrom } from '../src/lib/account/profile.ts';

const AUTH = 'https://auth.example.test';
const NAME = 'Made-up Listener';

/** The live feed, quiet: it only welcomes. */
async function quietFeed(page: Page) {
	await page.routeWebSocket(/\/api\/v1\/live$/, (ws) => {
		ws.send(JSON.stringify({ type: 'welcome', protocol: 1, last_event_id: 0 }));
		ws.onMessage((m) => {
			if (JSON.parse(String(m)).type === 'set') ws.send(JSON.stringify({ type: 'listening' }));
		});
	});
}

/** The combined deployment's answer for a signed-in listener, with the radio's own root as the server gives it. */
async function combinedAccount(page: Page, baseURL: string, passkeys = true) {
	const root = new URL('/', baseURL).toString();
	await page.route('**/api/v1/account', (r) =>
		r.fulfill({
			json: {
				signin: true,
				account: { id: 'made-up-account-69', name: NAME, email: 'listener@example.test' },
				profile: null,
				saves: false,
				...(passkeys && {
					passkeys: {
						add: `${AUTH}/if/flow/pagerarchive-passkey-setup/?return=${encodeURIComponent(root)}`,
						manage: `${AUTH}/if/user/settings/credentials`
					}
				})
			}
		})
	);
}

const menu = (page: Page) => page.getByRole('button', { name: new RegExp(`Account menu, ${NAME}`) });
const section = (page: Page) => page.getByRole('region', { name: 'Passkeys' });

test('the setup link comes back to the page it’s opened from, on the radio’s own site only', () => {
	test.skip(test.info().project.name !== 'chromium', 'no browser: once is enough');
	const add = `${AUTH}/if/flow/pagerarchive-passkey-setup/?return=${encodeURIComponent('https://radio.example.test/')}`;
	const back = (u: string) => new URL(u).searchParams.get('return');
	expect(back(passkeyAddFrom(add, 'https://radio.example.test/recent?order=oldest#top'))).toBe('https://radio.example.test/recent?order=oldest#top');
	expect(new URL(passkeyAddFrom(add, 'https://radio.example.test/recent')).pathname).toBe('/if/flow/pagerarchive-passkey-setup/');
	// Another site (another host, scheme or port) keeps the radio's root.
	for (const other of ['https://evil.example.test/', 'http://radio.example.test/', 'https://radio.example.test:8443/', 'not a url'])
		expect(passkeyAddFrom(add, other)).toBe(add);
	// A link with no return, or that won't parse, is left alone.
	expect(passkeyAddFrom(`${AUTH}/if/flow/pagerarchive-passkey-setup/`, 'https://radio.example.test/')).toBe(`${AUTH}/if/flow/pagerarchive-passkey-setup/`);
	expect(passkeyAddFrom('::', 'https://radio.example.test/')).toBe('::');
});

test.describe('beside PagerArchive', () => {
	test('the account menu’s Passkeys section', async ({ page, baseURL }) => {
		await combinedAccount(page, baseURL!);
		await quietFeed(page);
		await page.goto('/recent?order=oldest');
		await menu(page).click();
		const s = section(page);
		await expect(s).toBeVisible();
		await expect(s.getByRole('heading', { level: 2, name: 'Passkeys' })).toBeVisible();
		await expect(s).toContainText('Sign in with your fingerprint, face, phone or security key instead of typing your password.');
		await expect(s).toContainText('"Forgot password" still gets you back in if you lose a passkey.');
		await expect(s).toContainText('On the sign-in page, choose the email field: your browser offers your passkey there.');
		// Adding one opens the shared setup flow, coming back here.
		const add = new URL((await s.getByRole('link', { name: 'Add a passkey' }).getAttribute('href'))!);
		expect(`${add.origin}${add.pathname}`).toBe(`${AUTH}/if/flow/pagerarchive-passkey-setup/`);
		expect(add.searchParams.get('return')).toBe(new URL('/recent?order=oldest', baseURL).toString());
		await expect(s.getByRole('link', { name: 'See or remove your passkeys' })).toHaveAttribute('href', `${AUTH}/if/user/settings/credentials`);
		await expect(s.getByRole('link', { name: 'Add a passkey' })).not.toHaveAttribute('target', /./);
		// After My requests, before Sign out.
		const [req, sec, out] = await Promise.all([
			page.getByRole('link', { name: 'My requests' }).boundingBox(),
			s.boundingBox(),
			page.getByRole('button', { name: 'Sign out' }).boundingBox()
		]);
		expect(req!.y).toBeLessThan(sec!.y);
		expect(sec!.y + sec!.height).toBeLessThanOrEqual(out!.y + 1);
	});

	test('choosing Add a passkey goes to the setup flow', async ({ page, baseURL }) => {
		await combinedAccount(page, baseURL!);
		await quietFeed(page);
		let asked = '';
		await page.route(`${AUTH}/**`, (r) => {
			asked = r.request().url();
			return r.fulfill({ contentType: 'text/html', body: '<!doctype html><title>Made-up Authentik</title><p>Passkey setup</p>' });
		});
		await page.goto('/');
		await menu(page).click();
		await section(page).getByRole('link', { name: 'Add a passkey' }).click();
		await expect(page).toHaveTitle('Made-up Authentik');
		expect(new URL(asked).searchParams.get('return')).toBe(new URL('/', baseURL).toString());
	});

	for (const look of looks)
		for (const theme of themes)
			for (const width of widths)
				test(`the Passkeys section, ${look}, ${theme}, ${width}px`, async ({ page, context, baseURL }) => {
					test.setTimeout(90_000);
					await saveLook(context, baseURL!, look, theme);
					await page.setViewportSize({ width, height: 900 });
					await combinedAccount(page, baseURL!);
					await quietFeed(page);
					await page.goto('/');
					await inLook(page, look, theme);
					await menu(page).click();
					await expect(section(page)).toBeVisible();
					// The section is inside the menu, on a phone too.
					const box = (await section(page).boundingBox())!;
					expect(box.x).toBeGreaterThanOrEqual(0);
					expect(box.x + box.width).toBeLessThanOrEqual(width);
					await axe(page, width);
					await shot(page, `passkeys-${look}-${theme}-${width}`);
				});
});

test('no Passkeys section when the account names none', async ({ page, baseURL }) => {
	await combinedAccount(page, baseURL!, false);
	await quietFeed(page);
	await page.goto('/');
	await menu(page).click();
	await expect(page.getByRole('link', { name: 'My requests' })).toBeVisible();
	await expect(section(page)).toHaveCount(0);
	await expect(page.getByText('Add a passkey')).toHaveCount(0);
});

// Standalone (the e2e binary has no PAGERARCHIVE_URL): signed in for real
// from the root URL, the account names no passkeys and the menu shows none.
test('standalone: a signed-in listener sees no Passkeys section', async ({ page }) => {
	await quietFeed(page);
	await signIn(page, 'listener');
	const st = (await (await page.request.get('/api/v1/account')).json()) as { account?: unknown; passkeys?: unknown };
	expect(st.account).toBeTruthy();
	expect(st).not.toHaveProperty('passkeys');
	await page.getByRole('button', { name: /Account menu, / }).click();
	await expect(page.getByRole('link', { name: 'My requests' })).toBeVisible();
	await expect(page.getByRole('region', { name: 'Passkeys' })).toHaveCount(0);
});
