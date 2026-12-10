/// <reference types="node" />
// A69 (SPEC.md R137; ADR 0079): beside PagerArchive, the account menu's
// Passkeys link and the Passkeys page, linking to the radio's own hop for
// adding a passkey (/passkeys/add, which signs in and then opens the
// shared setup flow) and to Authentik's page for listing and removing
// them; and nobody else sees it.
//
// The account with passkeys is the test's own (the combined deployment's
// answer, as internal/account's tests check the server gives it), since
// the combined test binary has no sign-in. The hop itself, through a real
// Authentik with and without its session, is web/silent-tests'. The
// standalone half signs in for real, through the made-up Authentik, from
// the root URL.
import { test, expect, type Page } from '@playwright/test';
import { axe, inLook, looks, saveLook, shot, signIn, themes, widths } from './admin.ts';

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

/** The combined deployment's answer for a signed-in listener, as the server gives it. */
async function combinedAccount(page: Page, baseURL: string, passkeys = true) {
	const add = new URL('/passkeys/add', baseURL).toString();
	await page.route('**/api/v1/account', (r) =>
		r.fulfill({
			json: {
				signin: true,
				account: { id: 'made-up-account-69', name: NAME, email: 'listener@example.test' },
				profile: null,
				saves: false,
				...(passkeys && {
					passkeys: {
						add,
						manage: `${AUTH}/if/user/settings/credentials`
					}
				})
			}
		})
	);
}

const menu = (page: Page) => page.getByRole('button', { name: new RegExp(`Account menu, ${NAME}`) });
const menuLink = (page: Page) => page.getByRole('link', { name: 'Passkeys', exact: true });

test.describe('beside PagerArchive', () => {
	test('from the account menu to the Passkeys page', async ({ page, baseURL }) => {
		await combinedAccount(page, baseURL!);
		await quietFeed(page);
		await page.goto('/');
		await menu(page).click();
		// One row, after My requests, before Sign out.
		const [req, pk, out] = await Promise.all([
			page.getByRole('link', { name: 'My requests' }).boundingBox(),
			menuLink(page).boundingBox(),
			page.getByRole('button', { name: 'Sign out' }).boundingBox()
		]);
		expect(req!.y).toBeLessThan(pk!.y);
		expect(pk!.y).toBeLessThan(out!.y);
		await menuLink(page).click();
		await expect(page).toHaveURL(/\/passkeys$/);
		await expect(page.getByRole('heading', { level: 1, name: 'Passkeys' })).toBeVisible();
		const main = page.locator('main');
		await expect(main).toContainText('Sign in with your fingerprint, face, phone or security key instead of typing your password.');
		await expect(main).toContainText('"Forgot password" still gets you back in if you lose a passkey.');
		await expect(main).toContainText('On the sign-in page, choose the email field: your browser offers your passkey there.');
		// Adding one is the radio's own hop, which signs in first and then
		// opens the shared setup flow, coming back to this page.
		await expect(main.getByRole('link', { name: 'Add a passkey' })).toHaveAttribute('href', new URL('/passkeys/add', baseURL).toString());
		await expect(main.getByRole('link', { name: 'See or remove your passkeys' })).toHaveAttribute('href', `${AUTH}/if/user/settings/credentials`);
		for (const name of ['Add a passkey', 'See or remove your passkeys']) await expect(main.getByRole('link', { name })).not.toHaveAttribute('target', /./);
	});

	test("choosing Add a passkey loads the server's hop, not the app's page", async ({ page, baseURL }) => {
		await combinedAccount(page, baseURL!);
		await quietFeed(page);
		// The hop stands in for the server's sign-in and setup flow (the
		// test binary has no sign-in). The app's router would ask the server
		// nothing, and show its own page.
		let asked = '';
		await page.route(
			(u) => u.pathname === '/passkeys/add',
			(r) => {
				if (r.request().isNavigationRequest()) asked = r.request().url();
				return r.fulfill({ contentType: 'text/html', body: "<!doctype html><title>The server's hop</title><p>On to sign-in</p>" });
			}
		);
		await page.goto('/passkeys');
		await page.getByRole('link', { name: 'Add a passkey' }).click();
		await expect(page).toHaveTitle("The server's hop");
		expect(asked).toBe(new URL('/passkeys/add', baseURL).toString());
	});

	for (const look of looks)
		for (const theme of themes)
			for (const width of widths)
				test(`the Passkeys page, ${look}, ${theme}, ${width}px`, async ({ page, context, baseURL }) => {
					test.setTimeout(90_000);
					await saveLook(context, baseURL!, look, theme);
					await page.setViewportSize({ width, height: 800 });
					await combinedAccount(page, baseURL!);
					await quietFeed(page);
					await page.goto('/');
					await inLook(page, look, theme);
					await menu(page).click();
					await expect(menuLink(page)).toBeVisible();
					await axe(page, width);
					await shot(page, `passkeys-menu-${look}-${theme}-${width}`);
					await menuLink(page).click();
					await expect(page.getByRole('link', { name: 'Add a passkey' })).toBeVisible();
					await axe(page, width);
					await shot(page, `passkeys-page-${look}-${theme}-${width}`);
				});
});

test('no Passkeys link or links when the account names none', async ({ page, baseURL }) => {
	await combinedAccount(page, baseURL!, false);
	await quietFeed(page);
	await page.goto('/');
	await menu(page).click();
	await expect(page.getByRole('link', { name: 'My requests' })).toBeVisible();
	await expect(menuLink(page)).toHaveCount(0);
	await page.goto('/passkeys');
	await expect(page.getByText("Passkeys aren't available here. Sign in with your password.")).toBeVisible();
	await expect(page.getByRole('link', { name: 'Add a passkey' })).toHaveCount(0);
});

test('signed out, the Passkeys page offers sign-in', async ({ page }) => {
	await page.route('**/api/v1/account', (r) => r.fulfill({ json: { signin: true, account: null, profile: null, saves: false } }));
	await quietFeed(page);
	await page.goto('/passkeys');
	await expect(page.getByText('Sign in to add a passkey.')).toBeVisible();
	await expect(page.locator('main').getByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/auth/signin?return=%2Fpasskeys');
	await expect(page.getByRole('link', { name: 'Add a passkey' })).toHaveCount(0);
});

// Standalone (the e2e binary has no PAGERARCHIVE_URL): signed in for real
// from the root URL, the account names no passkeys and the menu shows none.
test('standalone: a signed-in listener sees no Passkeys', async ({ page }) => {
	await quietFeed(page);
	await signIn(page, 'listener');
	const st = (await (await page.request.get('/api/v1/account')).json()) as { account?: unknown; passkeys?: unknown };
	expect(st.account).toBeTruthy();
	expect(st).not.toHaveProperty('passkeys');
	await page.getByRole('button', { name: /Account menu, / }).click();
	await expect(page.getByRole('link', { name: 'My requests' })).toBeVisible();
	await expect(menuLink(page)).toHaveCount(0);
});
