/// <reference types="node" />
// Beside PagerArchive, the radio is for PagerArchive's users (SPEC.md R103,
// R107; ADR 0066): in a real browser, against the sign-in stack's
// Authentik, with the API's PAGERARCHIVE_URL set. scripts/ci/e2e-signin.sh
// makes the group pagerarchive-users, and RA_PA_ADMIN, a made-up user
// outside it whose account row says radio admin; each test makes its own
// other users, in the group or not.
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { answer, makeUser, passwordOf } from '../signin-tests/authentik.ts';

const group = 'pagerarchive-users';
const admin = process.env.RA_PA_ADMIN ?? '';

const menu = (page: Page) => page.getByRole('button', { name: /^Account menu/ });
const refusal = "RadioArchive here is for PagerArchive's users. Listening works as before.";

type Account = { account: { id: string; email?: string; admin: boolean } | null };
async function account(page: Page): Promise<Account> {
	const r = await page.request.get('/api/v1/account');
	expect(r.status()).toBe(200);
	return (await r.json()) as Account;
}

/** The pull request's screenshots (RA_SHOTS names a folder). */
async function shot(page: Page, name: string) {
	if (!process.env.RA_SHOTS) return;
	await page.screenshot({ path: `${process.env.RA_SHOTS}/${name}.png` });
}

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

/** A browser on the Listen page, settled after its own silent check. */
async function fresh(browser: Browser, width = 1280) {
	const context = await browser.newContext({ viewport: { width, height: width < 600 ? 800 : 900 } });
	const page = await context.newPage();
	await page.goto('/');
	await expect(page.getByRole('heading', { level: 2, name: 'Your listening set' })).toBeVisible({ timeout: 60_000 });
	await expect(menu(page)).toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
	return { context, page };
}

/** Signs in from the account menu, through Authentik's own pages. */
async function signIn(page: Page, baseURL: string, email: string) {
	await menu(page).click();
	await page.getByRole('link', { name: 'Sign in' }).click();
	await answer(page, { uidField: email });
	await answer(page, { password: passwordOf(email) });
	await page.waitForURL((u) => u.origin === new URL(baseURL).origin && !u.pathname.startsWith('/auth/'), { timeout: 60_000 });
	await expect(page.getByRole('heading', { level: 2, name: 'Your listening set' })).toBeVisible({ timeout: 30_000 });
}

test("one of PagerArchive's users signs in", async ({ browser, request, baseURL }) => {
	const member = await makeUser(request, 'pa-member', group);
	const { context, page } = await fresh(browser);
	await signIn(page, baseURL!, member);
	await expect(menu(page)).not.toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
	expect((await account(page)).account?.email).toBe(member);
	await context.close();
});

test('someone else is refused with the notice, and stays signed out; their silent check later is quiet', async ({ browser, request, baseURL }) => {
	const other = await makeUser(request, 'pa-other');
	for (const width of [1280, 390]) {
		const { context, page } = await fresh(browser, width);
		await signIn(page, baseURL!, other);
		await expect(page.getByRole('alert')).toHaveText(refusal);
		await expect(page).toHaveURL((u) => u.pathname === '/' && !u.searchParams.has('signin'));
		await expect(menu(page)).toHaveAccessibleName('Account menu, signed out');
		expect((await account(page)).account).toBeNull();
		await expect(page.getByRole('button', { name: 'Start listening' })).toBeEnabled();
		await shot(page, `not-pagerarchive-${width}`);
		if (width !== 1280) {
			await context.close();
			continue;
		}

		// A new browser session for the radio, Authentik's session kept: the
		// silent check finds them signed in at Authentik, is refused, and
		// comes back quietly, with the link's parameters, no notice and no
		// prompt.
		const seen = watch(context);
		await context.clearCookies({ name: 'ra_session' });
		await context.clearCookies({ name: 'ra_silent' });
		await page.goto('/?fireground=41');
		await expect(page.getByText('Fireground 41 is added to your listening set as priority.')).toBeVisible({ timeout: 60_000 });
		await expect(menu(page)).toHaveAccessibleName('Account menu, signed out');
		await expect(page.getByRole('alert')).toHaveCount(0);
		expect(seen).toEqual({ hops: 1, asked: 0 });
		await context.close();
	}
});

test('a radio admin outside the group is admitted; someone refused has no account', async ({ browser, request, baseURL }) => {
	test.skip(!admin, "RA_PA_ADMIN names the run's admin (scripts/ci/e2e-signin.sh)");
	const other = await makeUser(request, 'pa-refused');
	const refused = await fresh(browser);
	await signIn(refused.page, baseURL!, other);
	await expect(refused.page.getByRole('alert')).toHaveText(refusal);
	await refused.context.close();

	const { context, page } = await fresh(browser);
	await signIn(page, baseURL!, admin);
	await expect(menu(page)).not.toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
	expect((await account(page)).account?.admin).toBe(true);
	const r = await page.request.get('/api/v1/admin/accounts');
	expect(r.status()).toBe(200);
	const listed = await r.text();
	expect(listed).toContain(admin);
	expect(listed, "the refused user's row").not.toContain(other);
	await context.close();
});
