/// <reference types="node" />
// The Features page and Play on a speaker behind it (issue #274; SPEC.md
// R143-R143g, A78, A79; ADR 0082), signed in from the radio's root URL
// through the made-up Authentik (scripts/ci/e2e-web.sh). Who can see a
// feature is the whole radio's, so these are @live: one at a time, after
// the tests that run side by side, which find the speaker for everyone, as
// the fixture leaves it. Each test puts it back.
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { axe, inLook, looks, newPerson, ownLook, saveLook, shot, signIn, signInAsPerson, themes, widths } from './admin.ts';

const SPEAKER = 'Play on a speaker';

type Who = 'admin' | 'tester' | 'other' | 'signed out';

/** A browser of its own for each kind of listener: the fixture's admin, the fixture's listener (the tester), a listener of the test's own, and someone signed out. */
async function listeners(browser: Browser): Promise<{ pages: Record<Who, Page>; contexts: BrowserContext[] }> {
	const contexts: BrowserContext[] = [];
	const open = async () => {
		const c = await browser.newContext();
		contexts.push(c);
		return c.newPage();
	};
	const admin = await open();
	await ownLook(admin);
	await signIn(admin, 'admin');
	const tester = await open();
	await ownLook(tester);
	await signIn(tester, 'listener');
	const p = newPerson('features');
	const other = await open();
	await ownLook(other);
	expect(await signInAsPerson(other, p.key)).toBe(true);
	const anon = await open();
	return { pages: { admin, tester, other, 'signed out': anon }, contexts };
}

/**
 * Whether the Listen page shows Play on a speaker. Hidden is checked once
 * the page has read the account and its talkgroups, so a button that's
 * about to come can't be missed; and the server agrees: the speaker's link
 * answers 404 to anyone it isn't open to.
 */
async function seesSpeaker(page: Page, want: boolean, who: string) {
	const account = page.waitForResponse((r) => new URL(r.url()).pathname === '/api/v1/account');
	await page.goto('/');
	await account;
	await expect(page.getByRole('heading', { name: 'Your listening set' })).toBeVisible();
	const button = page.getByRole('button', { name: SPEAKER });
	if (want) {
		await expect(button, `${who} sees ${SPEAKER}`).toBeVisible();
	} else {
		// The account said no: nothing more is asked, and nothing comes.
		await page.waitForTimeout(500);
		await expect(button, `${who} sees no ${SPEAKER}`).toHaveCount(0);
	}
	const link = await page.request.get('/api/v1/account/speaker-link');
	expect(link.status(), `${who}'s speaker link`).toBe(want ? 200 : 404);
}

/** Chooses who can see the speaker on the open Features page, and waits for it to be saved. */
async function choose(page: Page, label: string) {
	const card = page.getByTestId('feature-speaker');
	await card.getByRole('radio', { name: label }).check();
	await expect(card.getByRole('status')).toHaveText(`Saved: ${SPEAKER}, ${label}.`);
	await expect(card.getByRole('radio', { name: label })).toBeChecked();
}

/** Puts the speaker back for everyone, with nobody chosen, as the fixture left it. */
async function putBack(browser: Browser) {
	const c = await browser.newContext();
	const page = await c.newPage();
	await signIn(page, 'admin');
	const h = { Origin: new URL(page.url()).origin, 'Content-Type': 'application/json' };
	const list = (await (await page.request.get('/api/v1/admin/features')).json()) as { features: { key: string; testers: { id: string }[] }[] };
	for (const t of list.features.find((f) => f.key === 'speaker')?.testers ?? []) {
		await page.request.delete(`/api/v1/admin/features/speaker/testers/${encodeURIComponent(t.id)}`, { headers: h });
	}
	const r = await page.request.put('/api/v1/admin/features/speaker', { headers: h, data: { access: 'everyone' } });
	expect(r.status()).toBe(200);
	await c.close();
}

test.afterEach(async ({ browser }) => {
	await putBack(browser);
});

test('@live the Features page: who sees Play on a speaker at Off, Admins, Chosen testers and Everyone', async ({ browser }) => {
	test.setTimeout(180_000);
	const { pages, contexts } = await listeners(browser);
	// The admin's Features page, in a tab of its own: their other tab is the Listen page.
	const admin = await pages.admin.context().newPage();
	await ownLook(admin);
	const all = (want: Record<Who, boolean>) => Promise.all((Object.keys(want) as Who[]).map((w) => seesSpeaker(pages[w], want[w], w)));

	// Reached from the Admin menu; the fixture left it for everyone.
	await admin.goto('/admin/accounts');
	await admin.locator('nav.side').getByRole('link', { name: 'Features' }).click();
	await expect(admin).toHaveURL(/\/admin\/features$/);
	await expect(admin).toHaveTitle('Features · Admin · RadioArchive');
	const card = admin.getByTestId('feature-speaker');
	await expect(card.getByRole('heading', { level: 2, name: SPEAKER })).toBeVisible();
	await expect(card.getByRole('group', { name: 'Who can see this?' }).getByRole('radio')).toHaveCount(4);
	await expect(card.getByRole('radio', { name: 'Everyone' })).toBeChecked();
	await expect(card.getByText('Every listener sees it, signed in or not.')).toBeVisible();
	await expect(card.getByRole('heading', { name: 'Chosen testers' })).toHaveCount(0);
	await all({ admin: true, tester: true, other: true, 'signed out': true });

	// Chosen testers: the people to choose from are asked for once it's the
	// choice; the search waits for them (PagerArchive's lesson).
	const people = admin.waitForResponse((r) => new URL(r.url()).pathname === '/api/v1/admin/accounts' && r.ok());
	await choose(admin, 'Chosen testers');
	await people;
	await expect(card.getByText('Nobody chosen yet, so only admins see it.')).toBeVisible();
	const find = card.getByRole('searchbox', { name: 'Add a tester by name or email' });
	// Admins aren't offered: they always count.
	await find.fill('Fixture Admin');
	await expect(card.getByText('Nobody else matches “Fixture Admin”.')).toBeVisible();
	await find.fill('fixture list');
	await card.getByRole('button', { name: 'Add Fixture Listener' }).click();
	await expect(card.getByRole('status')).toHaveText(`Fixture Listener can see ${SPEAKER} now.`);
	await expect(card.getByRole('list', { name: 'Chosen testers' }).getByRole('listitem')).toHaveText([/Fixture Listener/]);
	await expect(find).toHaveValue('');
	await expect(find).toBeFocused();
	await all({ admin: true, tester: true, other: false, 'signed out': false });

	// The tester's link carries its token; a speaker with it plays, one
	// without is told there's nothing there.
	const link = (await (await pages.tester.request.get('/api/v1/account/speaker-link')).json()) as { token: string };
	expect(link.token).toMatch(/^[A-Za-z0-9_-]{30,}$/);
	await pages.tester.getByRole('button', { name: SPEAKER }).click();
	await expect(pages.tester.getByRole('button', { name: 'Copy stream link' })).toHaveCount(0); // an empty set: nothing to copy
	const speaker = await browser.newContext();
	const withToken = await speaker.request.head(`/api/v1/stream.mp3?set=1001&token=${encodeURIComponent(link.token)}`);
	expect(withToken.status()).toBe(200);
	expect(withToken.headers()['content-type']).toBe('audio/mpeg');
	expect((await speaker.request.head('/api/v1/stream.mp3?set=1001')).status()).toBe(404);
	await speaker.close();

	await choose(admin, 'Admins');
	await expect(card.getByRole('heading', { name: 'Chosen testers' })).toHaveCount(0);
	await all({ admin: true, tester: false, other: false, 'signed out': false });

	await choose(admin, 'Off');
	await expect(card.getByText('Nobody sees it, admins included.')).toBeVisible();
	await all({ admin: false, tester: false, other: false, 'signed out': false });

	// Back to Chosen testers: the tester is still chosen. Taken off, they
	// see nothing of it.
	await choose(admin, 'Chosen testers');
	await expect(card.getByRole('list', { name: 'Chosen testers' })).toContainText('Fixture Listener');
	await card.getByRole('button', { name: 'Remove Fixture Listener' }).click();
	await expect(card.getByRole('status')).toHaveText(`Fixture Listener can't see ${SPEAKER} now, unless it's for everyone.`);
	await expect(card.getByText('Nobody chosen yet, so only admins see it.')).toBeVisible();
	await all({ admin: true, tester: false, other: false, 'signed out': false });

	await choose(admin, 'Everyone');
	await all({ admin: true, tester: true, other: true, 'signed out': true });

	// Each change is in the audit log.
	await admin.goto('/admin/audit?kind=feature');
	await expect(admin.getByText('Who can see it Chosen testers → Admins').first()).toBeVisible();
	await expect(admin.getByText('Chosen tester added: Fixture Listener').first()).toBeVisible();
	await expect(admin.getByText('Chosen tester removed: Fixture Listener').first()).toBeVisible();
	for (const c of contexts) await c.close();
});

test('@live the Features page at 1,280 and 375 px, light and dark: four whole-target choices, the chosen one ticked, the testers; axe passes', async ({ browser, baseURL }) => {
	test.setTimeout(420_000);
	// The listener has signed in, so they can be chosen.
	const lc = await browser.newContext();
	await signIn(await lc.newPage(), 'listener');
	await lc.close();
	for (const look of looks) {
		for (const theme of themes) {
			for (const width of widths) {
				const context = await browser.newContext({ viewport: { width, height: 900 } });
				await saveLook(context, baseURL!, look, theme);
				const page = await context.newPage();
				await ownLook(page);
				await signIn(page, 'admin');
				// Asked for as the page opens at Chosen testers, or once it's chosen.
				const people = page.waitForResponse((r) => new URL(r.url()).pathname === '/api/v1/admin/accounts' && r.ok());
				await page.goto('/admin/features');
				await inLook(page, look, theme);
				const card = page.getByTestId('feature-speaker');
				if (!(await card.getByRole('radio', { name: 'Chosen testers' }).isChecked())) await choose(page, 'Chosen testers');
				await people;
				if ((await card.getByRole('button', { name: 'Remove Fixture Listener' }).count()) === 0) {
					await card.getByRole('searchbox', { name: 'Add a tester by name or email' }).fill('Fixture');
					await card.getByRole('button', { name: 'Add Fixture Listener' }).click();
					await expect(card.getByRole('button', { name: 'Remove Fixture Listener' })).toBeVisible();
				}
				await card.getByRole('searchbox', { name: 'Add a tester by name or email' }).fill('made up');
				// Every choice a whole target, at least the look's --target either
				// way (44 px, or 36 px in console with a mouse); the chosen one
				// with a tick, the others with none; no dropdown.
				const target = await page.evaluate(() => parseFloat(getComputedStyle(document.querySelector('label.choice')!).minHeight));
				expect(target).toBeGreaterThanOrEqual(look === 'console' ? 36 : 44);
				for (const label of ['Off', 'Admins', 'Chosen testers', 'Everyone']) {
					const box = await card.locator('label.choice').filter({ hasText: label }).boundingBox();
					expect(box!.height, `${label}'s height`).toBeGreaterThanOrEqual(target);
					expect(box!.width, `${label}'s width`).toBeGreaterThanOrEqual(target);
				}
				await expect(card.locator('label.choice svg')).toHaveCount(1);
				await expect(card.locator('label.choice').filter({ hasText: 'Chosen testers' }).locator('svg')).toHaveCount(1);
				await expect(card.locator('select')).toHaveCount(0);
				if (width === 375) {
					// Two by two on a phone.
					const off = await card.locator('label.choice').filter({ hasText: 'Off' }).boundingBox();
					const testers = await card.locator('label.choice').filter({ hasText: 'Chosen testers' }).boundingBox();
					expect(testers!.y).toBeGreaterThan(off!.y + off!.height - 1);
				}
				await axe(page, width);
				if (look === 'harbour') await shot(page, `features-${width}-${theme}`);
				await context.close();
			}
		}
	}
});

test('@live Play on a speaker at Chosen testers, for an admin, light and dark, at 1,280 and 375 px', async ({ browser, baseURL }) => {
	test.setTimeout(120_000);
	const a = await browser.newContext();
	const ap = await a.newPage();
	await signIn(ap, 'admin');
	const h = { Origin: new URL(ap.url()).origin, 'Content-Type': 'application/json' };
	expect((await ap.request.put('/api/v1/admin/features/speaker', { headers: h, data: { access: 'testers' } })).status()).toBe(200);
	await a.close();
	for (const theme of themes) {
		for (const width of widths) {
			const context = await browser.newContext({ viewport: { width, height: 900 } });
			await saveLook(context, baseURL!, 'harbour', theme);
			const page = await context.newPage();
			await ownLook(page);
			await page.addInitScript(() => localStorage.setItem('radioarchive.listening-set', JSON.stringify({ v: 1, talkgroups: [{ id: 1001 }, { id: 1002, priority: true }] })));
			await signIn(page, 'admin');
			await seesSpeaker(page, true, 'the admin');
			await page.getByRole('button', { name: SPEAKER }).click();
			await expect(page.getByRole('button', { name: 'Copy stream link' })).toBeVisible();
			await axe(page, width);
			await shot(page, `listen-speaker-${width}-${theme}`);
			await context.close();
		}
	}
});
