/// <reference types="node" />
// Adding a passkey (SPEC.md R137, A69; ADR 0079) in a real browser, against
// the sign-in stack's Authentik, with the API beside PagerArchive
// (PAGERARCHIVE_URL set: scripts/ci/e2e-signin.sh). The setup flow needs an
// Authentik session, which the radio's own session outlives, so the
// Passkeys page's Add a passkey is the radio's hop, /passkeys/add: it signs
// in through the radio's sign-in, which asks again only with no Authentik
// session, and then opens the flow. This Authentik has no setup flow of
// its own (it's PagerArchive's), so the test checks the browser reaches its
// address, with the right return, and goes no further.
import { test, expect, type APIRequestContext, type BrowserContext, type Page } from '@playwright/test';
import { answer, makeUser, passwordOf } from '../signin-tests/authentik.ts';

const SETUP = '/if/flow/pagerarchive-passkey-setup/';
const menu = (page: Page) => page.getByRole('button', { name: /Account menu/ });

/**
 * Where the browser was sent to the setup flow to come back to, and the
 * Authentik sign-in pages it's shown. (A route can't answer for the flow:
 * the radio's redirect reaches it, and Playwright routes no redirect.)
 */
function watch(context: BrowserContext) {
	const seen = { asked: 0, back: [] as string[] };
	context.on('request', (r) => {
		if (!r.isNavigationRequest()) return;
		const u = new URL(r.url());
		if (u.pathname.startsWith('/if/flow/radioarchive-authentication')) seen.asked++;
		if (u.pathname === SETUP) seen.back.push(u.searchParams.get('return') ?? '');
	});
	return seen;
}

/** On the setup flow's address. */
const atSetup = (page: Page) => page.waitForURL((u) => u.pathname === SETUP, { timeout: 60_000 });

/** Signs in from the account menu as a new one of PagerArchive's users. */
async function signIn(page: Page, request: APIRequestContext, baseURL: string): Promise<string> {
	const email = await makeUser(request, 'passkeys', 'pagerarchive-users');
	await page.goto('/');
	await menu(page).click();
	await page.getByRole('link', { name: 'Sign in' }).click();
	await answer(page, { uidField: email });
	await answer(page, { password: passwordOf(email) });
	await page.waitForURL((u) => u.origin === new URL(baseURL).origin && !u.pathname.startsWith('/auth/'), { timeout: 60_000 });
	await expect(menu(page)).not.toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
	return email;
}

test('signed in to the radio with no Authentik session: Add a passkey asks to sign in, then opens the setup flow, coming back to the page', async ({
	browser,
	request,
	baseURL
}) => {
	const context = await browser.newContext();
	const seen = watch(context);
	const page = await context.newPage();
	const email = await signIn(page, request, baseURL!);
	// Authentik's browser session ends with the browser unless "remember
	// me" was ticked; the radio's lasts. Its cookies go, the radio's stay.
	await context.clearCookies({ name: /^authentik/ });
	seen.asked = 0;

	await page.goto('/passkeys');
	await page.getByRole('link', { name: 'Add a passkey' }).click();
	// Sign-in, not Authentik's "Flow does not apply to current user".
	await answer(page, { uidField: email });
	await answer(page, { password: passwordOf(email) });
	await atSetup(page);
	expect(seen.asked).toBeGreaterThan(0);
	expect(seen.back).toEqual([new URL('/passkeys', baseURL).toString()]);
	await context.close();
});

test("with an Authentik session, the app's hop goes straight to the setup flow and comes back to the root", async ({ browser, request, baseURL }) => {
	const context = await browser.newContext();
	const seen = watch(context);
	const page = await context.newPage();
	await signIn(page, request, baseURL!);
	seen.asked = 0;

	// As the Android app opens it, in a Custom Tab.
	await page.goto('/passkeys/add?return=/');
	await atSetup(page);
	expect(seen.asked, 'no sign-in page').toBe(0);
	expect(seen.back).toEqual([new URL('/', baseURL).toString()]);
	await context.close();
});
