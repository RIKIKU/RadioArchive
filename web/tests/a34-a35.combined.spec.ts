/// <reference types="node" />
// A34 and A35 (SPEC.md; ADR 0066) on the combined test stack that
// scripts/ci/e2e-combined.sh starts: the radio, with its own database,
// beside a real PagerArchive release, both signing in through PagerArchive's
// Authentik, which tells each app of a sign-out by back-channel over the
// shared network. The browser reaches radio.example.test, pager.example.test
// and auth.example.test through the run's edge, its HTTP proxy
// (RA_COMBINED_PROXY), so cookies on example.test are shared as on a real
// parent domain. The radio's live feed is the test's own
// (routeWebSocket), so no socket goes through the proxy.
//
// One story, in order (playwright.combined.config.ts): PagerArchive's first
// admin sets up their account and invites two people, who enrol as
// PagerArchive's own pages have them; each step uses the earlier ones'.
// Mailpit (mail.example.test), and Authentik's API with a token of its
// admin made for the run, are reached through the edge too.
import { test, expect, request as apiRequest, type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { passwordOf } from '../signin-tests/authentik.ts';

const RADIO = 'http://radio.example.test';
const PAGER = 'http://pager.example.test';
const AUTH = 'auth.example.test';
const OWNER = process.env.RA_OWNER_EMAIL ?? '';
const OUTSIDER = process.env.RA_OUTSIDER_EMAIL ?? '';
const refusal = "RadioArchive here is for PagerArchive's users. Listening works as before.";

test.skip(!process.env.RA_COMBINED_PROXY || !OWNER, 'the combined test stack: run through scripts/ci/e2e-combined.sh');
test.describe.configure({ mode: 'serial' });

/** Requests of the test's own, with no browser's cookies. */
let direct: APIRequestContext;
test.beforeAll(async () => {
	direct = await apiRequest.newContext({ proxy: { server: process.env.RA_COMBINED_PROXY ?? 'http://127.0.0.1:1' } });
});
test.afterAll(async () => {
	await direct.dispose();
});

// ── Mail, Authentik's API ─────────────────────────────────────────────────

/** The text of the newest email to `to` after `since` whose subject has `subject`. */
async function mail(to: string, subject: string, since: Date): Promise<string> {
	const deadline = Date.now() + 60_000;
	let seen: { ID: string; Created: string; Subject: string }[] = [];
	while (Date.now() < deadline) {
		const r = await direct.get(`${process.env.RA_MAILPIT_URL}/api/v1/search`, { params: { query: `to:"${to}"` } });
		seen = ((await r.json()) as { messages: typeof seen }).messages;
		const m = seen.find((m) => new Date(m.Created) > since && m.Subject.includes(subject));
		if (m) return ((await (await direct.get(`${process.env.RA_MAILPIT_URL}/api/v1/message/${m.ID}`)).json()) as { Text: string }).Text;
		await new Promise((r) => setTimeout(r, 500));
	}
	throw new Error(`no "${subject}" email to ${to} within 60 s; the catcher had: ${seen.map((m) => m.Subject).join(', ') || 'none'}`);
}

/** Authentik's API, as its admin, with the run's token. */
async function authentik(method: 'GET' | 'POST' | 'DELETE', path: string, data?: object) {
	const r = await direct.fetch(`${process.env.RA_AUTHENTIK_API}/api/v3/${path}`, {
		method,
		data,
		headers: { Authorization: `Bearer ${process.env.RA_AUTHENTIK_ADMIN_TOKEN}` }
	});
	expect(r.ok(), `${method} ${path}: ${r.status()}`).toBe(true);
	return r.status() === 204 ? undefined : await r.json();
}

type AkUser = { pk: number; is_active: boolean; groups: string[] };
const akUser = async (email: string) => ((await authentik('GET', `core/users/?email=${encodeURIComponent(email)}`)).results as AkUser[])[0];
const akGroup = async (name: string) => ((await authentik('GET', `core/groups/?name=${encodeURIComponent(name)}`)).results as { pk: string }[])[0];

/** Ends every Authentik session the user has, as an Authentik admin would. */
async function revokeSessions(email: string) {
	const user = await akUser(email);
	const sessions = (await authentik('GET', 'core/authenticated_sessions/?page_size=1000')).results as { uuid: string; user: number | { pk: number } }[];
	const own = sessions.filter((s) => (typeof s.user === 'number' ? s.user : s.user.pk) === user.pk);
	expect(own.length, 'the user has Authentik sessions').toBeGreaterThan(0);
	for (const s of own) await authentik('DELETE', `core/authenticated_sessions/${s.uuid}/`);
}

// ── Browsers ──────────────────────────────────────────────────────────────

/**
 * A new browser, its radio pages given the test's quiet live feed. It
 * counts the radio's silent hops, and Authentik's sign-in pages it's shown
 * (a prompt), as the silent sign-in tests do.
 */
async function browserFor(browser: Browser, width = 1280) {
	const context = await browser.newContext({ viewport: { width, height: width < 600 ? 800 : 900 } });
	await context.routeWebSocket(/\/api\/v1\/live$/, (ws) => {
		ws.send(JSON.stringify({ type: 'welcome', protocol: 1, last_event_id: 0 }));
		ws.onMessage((m) => {
			if (JSON.parse(String(m)).type === 'set') ws.send(JSON.stringify({ type: 'listening' }));
		});
	});
	const seen = { hops: 0, asked: 0 };
	context.on('request', (r) => {
		const u = new URL(r.url());
		if (u.host === 'radio.example.test' && u.pathname === '/auth/signin' && u.searchParams.get('silent') === '1') seen.hops++;
		if (r.isNavigationRequest() && u.host === AUTH && /^\/if\/flow\/[a-z-]*authentication/.test(u.pathname)) seen.asked++;
	});
	const page = await context.newPage();
	return { context, page, seen };
}

/** Answers one of Authentik's flow pages; it redraws while its overlay is up. */
async function answer(page: Page, fields: Record<string, string>) {
	const first = page.locator(`input[name="${Object.keys(fields)[0]}"]`);
	await expect(first).toBeVisible({ timeout: 60_000 });
	await expect(page.locator('ak-loading-overlay')).toHaveCount(0, { timeout: 30_000 });
	for (const [name, value] of Object.entries(fields)) await page.locator(`input[name="${name}"]`).fill(value);
	await page.locator('button[type="submit"]').click();
}

/** Authentik's enrolment pages: name and password, then the emailed code. */
async function enrol(page: Page, email: string, name: string) {
	const since = new Date(Date.now() - 2000);
	await answer(page, { name, password: passwordOf(email), password_repeat: passwordOf(email) });
	const code = /\b\d{6}\b/.exec(await mail(email, 'code', since))?.[0];
	expect(code, 'a code in the email').toBeTruthy();
	await answer(page, { code: code! });
}

/** In PagerArchive, signed in, on its message list. */
async function inPager(page: Page) {
	await page.waitForURL((u) => u.origin === PAGER && u.pathname === '/', { timeout: 60_000 });
	await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible({ timeout: 30_000 });
}

/** Signs in to PagerArchive from its address, on Authentik's pages. */
async function signInToPager(page: Page, email: string) {
	await page.goto(`${PAGER}/`);
	await page.waitForURL((u) => u.host === AUTH && u.pathname.startsWith('/if/flow/'), { timeout: 60_000 });
	await answer(page, { uidField: email });
	await answer(page, { password: passwordOf(email) });
	await inPager(page);
}

const pagerSignedIn = async (page: Page) => (await page.request.get(`${PAGER}/api/v1/me`)).status() === 200;
type Account = { account: { email?: string; admin: boolean } | null };
async function radioAccount(page: Page): Promise<Account['account']> {
	const r = await page.request.get(`${RADIO}/api/v1/account`);
	expect(r.status()).toBe(200);
	return ((await r.json()) as Account).account;
}

const menu = (page: Page) => page.getByRole('button', { name: /^Account menu/ });

/** On the radio's Listen page, settled after its own silent check. */
async function inRadio(page: Page) {
	await page.waitForURL((u) => u.origin === RADIO && !u.pathname.startsWith('/auth/'), { timeout: 60_000 });
	await expect(page.getByRole('heading', { level: 2, name: 'Your listening set' })).toBeVisible({ timeout: 30_000 });
}

/** The radio, signed in from its account menu. */
async function signInToRadio(page: Page) {
	await menu(page).click();
	await page.getByRole('link', { name: 'Sign in' }).click();
	// The account menu says so once the page is back from Authentik.
	await expect(menu(page)).not.toHaveAccessibleName('Account menu, signed out', { timeout: 60_000 });
	await inRadio(page);
}

/** The pull request's screenshots (RA_SHOTS), at the page's width and a phone's. */
async function shots(page: Page, name: string) {
	if (!process.env.RA_SHOTS) return;
	const size = page.viewportSize()!;
	for (const width of [1280, 375]) {
		await page.setViewportSize({ width, height: width < 600 ? 800 : 900 });
		await page.mouse.move(0, 0);
		await page.waitForTimeout(300);
		await page.screenshot({ path: `${process.env.RA_SHOTS}/${name}-${width}.png` });
	}
	await page.setViewportSize(size);
}

// ── The people ────────────────────────────────────────────────────────────

const run = Date.now().toString(36);
const B = `listener-b-${run}@example.test`;
const C = `listener-c-${run}@example.test`;
/** A browser of its own: its context, its page, and what it was shown. */
type Browsing = Awaited<ReturnType<typeof browserFor>>;
let owner: Browsing;
let b: Browsing;
let c: Browsing;

/** The owner invites `email` from PagerArchive's invite page; they enrol in a browser of their own. */
async function invite(browser: Browser, email: string, name: string) {
	const since = new Date(Date.now() - 2000);
	await owner.page.goto(`${PAGER}/account/invite`);
	await owner.page.getByLabel('Their email address').fill(email);
	await owner.page.getByRole('button', { name: 'Send invitation' }).click();
	await expect(owner.page.getByRole('status').filter({ hasText: `Invitation sent to ${email}` })).toBeVisible({ timeout: 30_000 });
	const link = /https?:\/\/\S+itoken=[0-9a-f-]+/.exec(await mail(email, 'invited', since))?.[0];
	expect(link, 'the invitation link').toBeTruthy();
	const them = await browserFor(browser);
	await them.page.goto(link!);
	await enrol(them.page, email, name);
	await inPager(them.page);
	return them;
}


test("PagerArchive's first admin sets up their account and invites two people, who enrol", async ({ browser }) => {
	test.setTimeout(300_000);
	// The first admin (INITIAL_ADMIN_EMAIL, the radio's too), as
	// PagerArchive's guide has them: its sign-in page offers the set-up.
	owner = await browserFor(browser);
	await owner.page.goto(`${PAGER}/`);
	await owner.page.waitForURL((u) => u.origin === PAGER && u.pathname === '/signin', { timeout: 120_000 });
	await owner.page.getByRole('button', { name: 'Set up the first admin' }).click();
	await enrol(owner.page, OWNER, 'Owner Person');
	await inPager(owner.page);
	await expect(owner.page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Admin' })).toBeVisible();

	// Enrolment puts PagerArchive's users in pagerarchive-users, which the
	// radio admits. The first admin's set-up is an enrolment too.
	const users = await akGroup('pagerarchive-users');
	expect(users, 'the group pagerarchive-users').toBeTruthy();
	expect((await akUser(OWNER)).groups, 'the first admin is in pagerarchive-users').toContain(users.pk);
	// They see the switcher (PagerArchive's RADIOARCHIVE_GROUP), for the
	// screenshots: an admin's Show switcher does the same.
	await authentik('POST', `core/groups/${(await akGroup('radioarchive-preview')).pk}/add_user/`, { pk: (await akUser(OWNER)).pk });

	b = await invite(browser, B, 'Listener Bee');
	c = await invite(browser, C, 'Listener Cee');
	for (const email of [B, C]) expect((await akUser(email)).groups, `${email} is in pagerarchive-users`).toContain(users.pk);
	console.log(`${OWNER} set up PagerArchive's first admin, and invited ${B} and ${C}, who enrolled; all three are in pagerarchive-users`);
});

test('A34 1: signed in to PagerArchive, the radio opens signed in, with no prompt', async () => {
	for (const who of [b, owner]) {
		who.seen.hops = who.seen.asked = 0;
		await who.page.goto(`${RADIO}/`);
		await inRadio(who.page);
		await expect(menu(who.page)).not.toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
		expect(who.seen, 'one silent hop, no sign-in page').toEqual({ hops: 1, asked: 0 });
	}
	expect(await radioAccount(b.page)).toMatchObject({ email: B, admin: false });
	// The radio's first admin is PagerArchive's: INITIAL_ADMIN_EMAIL, admitted.
	expect(await radioAccount(owner.page)).toMatchObject({ email: OWNER, admin: true });
	await shots(b.page, 'a34-radio-signed-in-silently');
});

test('A34 2: with no Authentik session the radio opens signed out, and listening works', async ({ browser }) => {
	const anon = await browserFor(browser);
	// A fireground link from one of PagerArchive's pages.
	await anon.page.goto(`${RADIO}/?fireground=41`);
	await inRadio(anon.page);
	await expect(menu(anon.page)).toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
	expect(anon.seen, 'one silent hop, no sign-in page').toEqual({ hops: 1, asked: 0 });
	expect(await radioAccount(anon.page)).toBeNull();
	await expect(anon.page.getByText('Fireground 41 is added to your listening set as priority.')).toBeVisible();
	const player = anon.page.getByRole('region', { name: 'Player' });
	await player.getByRole('button', { name: 'Start listening' }).click();
	await expect(player.getByRole('button', { name: 'Stop listening' })).toBeVisible({ timeout: 15_000 });
	await anon.context.close();
});

test('A34 3: signing out of PagerArchive signs the radio out within 5 s', async () => {
	expect(await radioAccount(b.page)).not.toBeNull();
	await b.page.goto(`${PAGER}/`);
	await inPager(b.page);
	await menu(b.page).click();
	await b.page.getByRole('button', { name: 'Sign out' }).click();
	await b.page.waitForURL((u) => u.origin === PAGER && u.pathname === '/signin', { timeout: 30_000 });
	const out = Date.now();
	expect(await pagerSignedIn(b.page), 'signed out of PagerArchive').toBe(false);
	await expect.poll(() => radioAccount(b.page), { timeout: 5_000, message: "the radio's session ends" }).toBeNull();
	console.log(`A34 3: the radio was signed out ${Date.now() - out} ms after PagerArchive's sign-out`);
	await b.page.goto(`${RADIO}/`);
	await inRadio(b.page);
	await expect(menu(b.page)).toHaveAccessibleName('Account menu, signed out');
});

test("A34 4: signing out of the radio signs PagerArchive out at its next request", async () => {
	await signInToPager(b.page, B);
	await b.page.goto(`${RADIO}/`);
	await inRadio(b.page);
	// This browser session made its silent check already: signing in from
	// the menu, Authentik knows them, so there's no prompt either.
	b.seen.asked = 0;
	await signInToRadio(b.page);
	expect(b.seen.asked, 'no sign-in page').toBe(0);
	expect(await radioAccount(b.page)).toMatchObject({ email: B });
	await menu(b.page).click();
	await b.page.getByRole('button', { name: 'Sign out' }).click();
	await b.page.waitForURL((u) => u.origin === RADIO && u.pathname === '/', { timeout: 30_000 });
	await expect(b.page.getByRole('status').filter({ hasText: "You're signed out." })).toBeVisible();
	const out = Date.now();
	await expect.poll(() => pagerSignedIn(b.page), { timeout: 5_000, message: "PagerArchive's session ends" }).toBe(false);
	console.log(`A34 4: PagerArchive was signed out ${Date.now() - out} ms after the radio's sign-out`);
	// Its next page wants a sign-in again.
	await b.page.goto(`${PAGER}/`);
	await b.page.waitForURL((u) => u.host === AUTH, { timeout: 60_000 });
	await expect(b.page.locator('input[name="uidField"]')).toBeVisible({ timeout: 60_000 });
});

test("A34 5: deactivated in PagerArchive, the user's radio session ends", async () => {
	await answer(b.page, { uidField: B });
	await answer(b.page, { password: passwordOf(B) });
	await inPager(b.page);
	await b.page.goto(`${RADIO}/`);
	await inRadio(b.page);
	await signInToRadio(b.page);
	expect(await radioAccount(b.page)).toMatchObject({ email: B });
	// The first admin deactivates them, as PagerArchive's Users page does.
	const users = (await (await owner.page.request.get(`${PAGER}/api/v1/admin/users`)).json()) as { id: number; email: string }[];
	const id = users.find((u) => u.email === B)?.id;
	expect(id, `${B} on PagerArchive's Users`).toBeTruthy();
	const r = await owner.page.request.post(`${PAGER}/api/v1/admin/users/${id}/deactivate`, { data: {} });
	expect(r.status(), await r.text()).toBe(200);
	const at = Date.now();
	await expect.poll(() => radioAccount(b.page), { timeout: 5_000, message: "the radio's session ends" }).toBeNull();
	console.log(`A34 5: the radio's session ended ${Date.now() - at} ms after PagerArchive's deactivation`);
	expect((await akUser(B)).is_active, 'switched off in Authentik').toBe(false);
	await b.context.close();
});

test('A34 6: disabled in the radio, PagerArchive refuses the user', async ({ browser }) => {
	// The radio reaches Authentik's API in this setup (its accounts service
	// account, RA_AUTHENTIK_API_TOKEN in PagerArchive's Authentik), so a
	// radio admin's Disable switches the user off there too.
	await c.page.goto(`${RADIO}/`);
	await inRadio(c.page);
	await expect(menu(c.page)).not.toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
	expect(await radioAccount(c.page)).toMatchObject({ email: C });
	expect(await pagerSignedIn(c.page)).toBe(true);

	await owner.page.goto(`${RADIO}/admin/accounts`);
	const row = owner.page.getByRole('row').filter({ hasText: C });
	await row.getByRole('button', { name: /^Disable / }).click();
	await owner.page.getByRole('region', { name: /^Disable .*\?$/ }).getByRole('button', { name: /^Disable / }).click();
	await expect(row).toContainText('Disabled');
	await expect(row).not.toContainText('not yet in Authentik');
	const at = Date.now();
	await expect.poll(() => pagerSignedIn(c.page), { timeout: 5_000, message: "PagerArchive's session ends" }).toBe(false);
	console.log(`A34 6: PagerArchive's session ended ${Date.now() - at} ms after the radio's Disable`);
	expect((await akUser(C)).is_active, 'switched off in Authentik').toBe(false);
	await c.context.close();

	// Nor can they sign in to PagerArchive again: Authentik refuses them.
	const again = await browserFor(browser);
	await again.page.goto(`${PAGER}/`);
	await again.page.waitForURL((u) => u.host === AUTH && u.pathname.startsWith('/if/flow/'), { timeout: 60_000 });
	await answer(again.page, { uidField: C });
	await answer(again.page, { password: passwordOf(C) });
	await again.page.waitForTimeout(3000);
	expect(new URL(again.page.url()).host, 'still on Authentik').toBe(AUTH);
	expect(await pagerSignedIn(again.page)).toBe(false);
	await again.context.close();
});

test("A34 7: someone who isn't one of PagerArchive's users is refused by the radio", async ({ browser }) => {
	test.skip(!OUTSIDER, 'RA_OUTSIDER_EMAIL is not set');
	const users = await akGroup('pagerarchive-users');
	expect((await akUser(OUTSIDER)).groups).not.toContain(users.pk);
	const them = await browserFor(browser);
	await them.page.goto(`${RADIO}/`);
	await inRadio(them.page);
	await expect(menu(them.page)).toHaveAccessibleName('Account menu, signed out', { timeout: 30_000 });
	await menu(them.page).click();
	await them.page.getByRole('link', { name: 'Sign in' }).click();
	await answer(them.page, { uidField: OUTSIDER });
	await answer(them.page, { password: passwordOf(OUTSIDER) });
	await them.page.waitForURL((u) => u.origin === RADIO && u.searchParams.get('signin') === 'not_pagerarchive', { timeout: 60_000 });
	await expect(them.page.getByRole('alert')).toHaveText(refusal);
	expect(await radioAccount(them.page)).toBeNull();
	await shots(them.page, 'a34-radio-not-pagerarchive');
	await them.context.close();
});

test("A35: the look and theme chosen in the radio are PagerArchive's next page's first paint", async () => {
	const page = owner.page;
	await page.goto(`${RADIO}/`);
	await inRadio(page);
	await menu(page).click();
	await page.getByLabel('Look').selectOption('console');
	await page.keyboard.press('Escape');
	await expect(page.locator('html')).toHaveAttribute('data-look', 'console');
	// The response's own HTML, before any script runs.
	let res = await page.goto(`${PAGER}/`);
	expect(await res!.text()).toMatch(/<html[^>]* data-look="console"/);
	await inPager(page);

	await page.goto(`${RADIO}/`);
	await inRadio(page);
	await menu(page).click();
	await page.getByLabel('Colour theme').selectOption('dark');
	await page.keyboard.press('Escape');
	await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
	await shots(page, 'a35-radio-console-dark');
	res = await page.goto(`${PAGER}/`);
	const html = await res!.text();
	expect(html).toMatch(/<html[^>]* data-look="console"/);
	expect(html).toMatch(/<html[^>]* data-theme="dark"/);
	await inPager(page);
	await shots(page, 'a35-pager-console-dark');
	console.log('A35: after Console and dark were chosen in the radio, PagerArchive\'s next page came with data-look="console" and data-theme="dark"');
});

test("PagerArchive's own sign-out, with the radio on the shared network", async ({ browser }) => {
	// Authentik's back-channel reaches PagerArchive's API, not the radio's:
	// an Authentik session ended elsewhere (an admin revoking it) ends a
	// PagerArchive-only browser's session within 5 s.
	const only = await browserFor(browser);
	await signInToPager(only.page, OWNER);
	expect(await pagerSignedIn(only.page)).toBe(true);
	await revokeSessions(OWNER);
	await expect.poll(() => pagerSignedIn(only.page), { timeout: 5_000, message: "PagerArchive's session ends" }).toBe(false);
	// And its own Sign out works as alone: back to its signed-out page, and
	// the way back in asks again.
	await signInToPager(only.page, OWNER);
	await menu(only.page).click();
	await only.page.getByRole('button', { name: 'Sign out' }).click();
	await only.page.waitForURL((u) => u.origin === PAGER && u.pathname === '/signin', { timeout: 30_000 });
	expect(new URL(only.page.url()).search).toBe('?signed_out=1');
	expect(await pagerSignedIn(only.page)).toBe(false);
	await only.page.goto(`${PAGER}/`);
	await only.page.waitForURL((u) => u.host === AUTH, { timeout: 60_000 });
	await expect(only.page.locator('input[name="uidField"]')).toBeVisible({ timeout: 60_000 });
	await only.context.close();
	await owner.context.close();
});
