/// <reference types="node" />
// Alias requests (issue #205; SPEC.md R131-R136, A63-A68; ADR 0077), from
// the radio's root URL, as a listener and as the fixture's admin, through
// the made-up Authentik (scripts/ci/e2e-web.sh). Each test that changes a
// radio stores a call of its own from a made-up radio of its own with the
// fixture's command (RA_WEBFIXTURE), so it's @live (one at a time); each
// listener is a person of the test's own (newPerson), so their limits
// never meet another test's.
import { test, expect, type Browser, type Page } from '@playwright/test';
import { execFile } from 'node:child_process';
import { axe, inLook, looks, newPerson, ownLook, saveLook, shot, signIn, signInAsPerson, themes, widths } from './admin.ts';
import { env } from './live.ts';

function fixture(...args: string[]): Promise<string> {
	return new Promise((resolve, reject) =>
		execFile(env('RA_WEBFIXTURE'), [env('RA_DATABASE_URL'), ...args], { timeout: 30_000 }, (err, out, stderr) =>
			err ? reject(new Error(`${err.message}\n${stderr}`)) : resolve(out.trim())
		)
	);
}

/** A made-up radio of the test's own, heard on a call on 1001 stored now. */
async function heardRadio(): Promise<number> {
	const unit = 60000 + Math.floor(Math.random() * 30000);
	await fixture('call', 'Bench', env('RA_RECORDINGS'), '1001', String(unit));
	return unit;
}

/** A new browser signed in as a new listener of the test's own. */
async function listenerIn(browser: Browser, word: string) {
	const p = newPerson(word);
	const context = await browser.newContext();
	const page = await context.newPage();
	expect(await signInAsPerson(page, p.key)).toBe(true);
	return { ...p, page };
}

/** From Recent calls, as a listener goes: the row with the radio, then the radio's link. */
async function openFromRecent(page: Page, unit: number) {
	await page.goto('/');
	await page.locator('nav.side').getByRole('link', { name: 'Recent calls' }).click();
	await expect(page).toHaveURL(/\/recent/);
	const link = page.locator('ul.calls').getByRole('link', { name: String(unit), exact: true }).first();
	await expect(link).toBeVisible({ timeout: 15_000 });
	await expect(link).toHaveAttribute('data-bare', 'yes');
	await shot(page, 'alias-recent-row-1280');
	await link.click();
	await expect(page).toHaveURL(new RegExp(`/units/${unit}$`));
}

const card = (page: Page, title: string) => page.getByTestId('alias-request').filter({ has: page.getByRole('heading', { name: title }) });

test('@live A63: a listener suggests an alias for a bare radio ID from Recent calls; the admin sees the count, approves it; the listener sees it approved and the radio named', async ({ page, browser }) => {
	test.setTimeout(3 * 60_000);
	const unit = await heardRadio();
	const sam = await listenerIn(browser, 'suggest');
	const l = sam.page;

	await openFromRecent(l, unit);
	await expect(l.getByRole('heading', { level: 1, name: `Unit ${unit}` })).toBeVisible();
	await expect(l.getByText('It has no alias yet: its calls show its radio ID.')).toBeVisible();
	await l.getByRole('button', { name: 'Suggest an alias' }).click();
	const form = l.getByTestId('request-form');
	// Checked as typed, by the server's rule.
	await form.getByRole('textbox', { name: /^Alias/ }).fill('=Engine');
	await form.getByRole('button', { name: 'Send request' }).click();
	await expect(form.getByText('An alias can\'t start with "=", "+", "-" or "@".')).toBeVisible();
	await form.getByRole('textbox', { name: /^Alias/ }).fill('Engine 63');
	await form.getByLabel('Note for the admins').fill('Heard it at the fire on the hill');
	await form.getByRole('button', { name: 'Send request' }).click();
	await expect(l.getByText('Your request was sent. An admin will review it; follow it in My requests.')).toBeVisible();
	const mine = card(l, `New alias for ${unit}`);
	await expect(mine.getByTestId('request-status')).toHaveText('Waiting');
	await expect(mine).toContainText('Engine 63');

	// The admin: a count on Alias requests, then the review.
	await ownLook(page);
	await signIn(page, 'admin');
	const entry = page.locator('nav.side').getByRole('link', { name: /^Alias requests/ });
	await expect(entry).toContainText(/\d/);
	await entry.click();
	await expect(page).toHaveURL(/\/admin\/requests$/);
	await expect(page).toHaveTitle('Alias requests · Admin · RadioArchive');
	const review = card(page, `New alias for ${unit}`);
	await expect(review).toContainText(`Requested by ${sam.name} (${sam.email})`);
	await expect(review).toContainText('Heard it at the fire on the hill');
	await review.getByRole('button', { name: `Approve: the new alias for ${unit}` }).click();
	await expect(page.getByText(`Approved the new alias for ${unit}.`)).toBeVisible();
	await expect(review).toHaveCount(0);
	// Its page, for the admin: the alias, and the history naming both.
	await page.goto(`/units/${unit}`);
	await expect(page.getByRole('heading', { level: 1, name: 'Engine 63' })).toBeVisible();
	await expect(page.locator('.history')).toContainText('Added as “Engine 63”');
	await expect(page.locator('.history')).toContainText(`requested by ${sam.name} (${sam.email}), approved by Fixture Admin`);
	await shot(page, 'alias-unit-history-1280');

	// The listener: My requests from the account menu, approved; the radio named, no history.
	await l.goto('/');
	await l.getByRole('button', { name: `Account menu, ${sam.name}` }).click();
	await l.getByRole('link', { name: 'My requests' }).click();
	await expect(l).toHaveURL(/\/requests$/);
	await expect(l.getByTestId('closed-requests').getByTestId('alias-request').filter({ hasText: `New alias for ${unit}` }).getByTestId('request-status')).toHaveText('Approved');
	await l.goto(`/units/${unit}`);
	await expect(l.getByRole('heading', { level: 1, name: 'Engine 63' })).toBeVisible();
	await expect(l.locator('.history')).toHaveCount(0);
	await expect(l.getByRole('button', { name: 'Suggest a better alias' })).toBeVisible();
	await l.context().close();
});

test('@live A64, A65: a better alias rejected with feedback; a change "changed since requested"; an add the admin beat can\'t be approved', async ({ page, browser }) => {
	test.setTimeout(3 * 60_000);
	const named = await heardRadio();
	const bare = await heardRadio();
	await ownLook(page);
	await signIn(page, 'admin');
	// The admin names one radio first, from its page: the system and ID filled in.
	await page.goto(`/units/${named}`);
	await expect(page.getByRole('heading', { level: 2, name: 'Add this unit' })).toBeVisible();
	await page.getByRole('textbox', { name: /^Alias/ }).fill('Pumper 64');
	await page.getByRole('button', { name: 'Add the unit' }).click();
	await expect(page.getByText(`Added: ${named} is “Pumper 64” now.`)).toBeVisible();
	await expect(page.getByRole('heading', { level: 1, name: 'Pumper 64' })).toBeVisible();

	const sam = await listenerIn(browser, 'reject');
	const l = sam.page;
	await l.goto(`/units/${named}`);
	await l.getByRole('button', { name: 'Suggest a better alias' }).click();
	await expect(l.getByRole('textbox', { name: /^Alias/ })).toHaveValue('Pumper 64');
	await l.getByRole('textbox', { name: /^Alias/ }).fill('Pumper 64 North');
	await l.getByRole('button', { name: 'Send request' }).click();
	await expect(card(l, `Change “Pumper 64” (${named})`).getByTestId('request-status')).toHaveText('Waiting');
	// One waiting per radio: the page shows theirs, with Edit and Withdraw.
	await expect(l.getByRole('button', { name: 'Suggest a better alias' })).toHaveCount(0);

	await l.goto(`/units/${bare}`);
	await l.getByRole('button', { name: 'Suggest an alias' }).click();
	await l.getByRole('textbox', { name: /^Alias/ }).fill('Tanker 65');
	await l.getByRole('button', { name: 'Send request' }).click();
	await expect(l.getByText('Your request was sent.', { exact: false })).toBeVisible();

	// The admin renames the one and names the other directly before reviewing.
	await page.goto(`/units/${named}`);
	await page.getByRole('textbox', { name: /^Alias/ }).fill('Pumper 64 South');
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText(`Saved: ${named} is “Pumper 64 South” now.`)).toBeVisible();
	await page.goto(`/units/${bare}`);
	await page.getByRole('textbox', { name: /^Alias/ }).fill('Tanker Sixty-five');
	await page.getByRole('button', { name: 'Add the unit' }).click();
	await expect(page.getByText(`Added: ${bare} is “Tanker Sixty-five” now.`)).toBeVisible();

	await page.goto('/admin/requests');
	const change = card(page, `Change “Pumper 64 South” (${named})`);
	await expect(change).toContainText('Changed since requested');
	await expect(change.getByRole('row', { name: /Alias/ })).toContainText('Pumper 64 South');
	await expect(change.getByRole('row', { name: /Alias/ })).toContainText('Pumper 64 North');
	const add = card(page, `New alias for ${bare}`);
	await expect(add).toContainText(`${bare} now has the alias “Tanker Sixty-five”: this request can't be approved.`);
	await expect(add.getByRole('button', { name: /^Approve/ })).toBeDisabled();
	await shot(page, 'alias-requests-review-1280');
	await page.setViewportSize({ width: 375, height: 800 });
	await shot(page, 'alias-requests-review-375');
	await page.setViewportSize({ width: 1280, height: 720 });

	// Rejecting needs feedback.
	await change.getByRole('button', { name: /^Reject/ }).click();
	await change.getByRole('button', { name: 'Reject', exact: true }).click();
	await expect(change.getByText("Say why it's rejected: they'll see this.")).toBeVisible();
	await change.getByLabel('Feedback for the person who asked').fill('It stays South: the brigade renamed it.');
	await change.getByRole('button', { name: 'Reject', exact: true }).click();
	await expect(page.getByText(`Rejected the request for “Pumper 64 South” (${named}).`)).toBeVisible();
	// The rejection is in the audit log.
	const audit = (await (await page.request.get('/api/v1/admin/audit?kind=alias_request')).json()) as { entries: { action: string }[] };
	expect(audit.entries.length).toBeGreaterThan(0);

	await l.goto('/requests');
	const closed = l.getByTestId('closed-requests').getByTestId('alias-request').filter({ hasText: `(${named})` });
	await expect(closed.getByTestId('request-status')).toHaveText('Rejected');
	await expect(closed).toContainText('It stays South: the brigade renamed it.');
	const waiting = card(l, `New alias for ${bare}`);
	await expect(waiting).toContainText(`${bare} now has the alias “Tanker Sixty-five”`);
	// Withdrawn by its owner.
	await waiting.getByRole('button', { name: `Withdraw: request for ${bare}` }).click();
	await waiting.getByRole('button', { name: 'Withdraw', exact: true }).click();
	await expect(l.getByText('Request withdrawn.')).toBeVisible();
	await expect(l.getByTestId('closed-requests').getByTestId('alias-request').filter({ hasText: `New alias for ${bare}` }).getByTestId('request-status')).toHaveText(
		'Withdrawn'
	);
	await l.context().close();
});

test('a radio heard only on hidden 1003 is "This unit isn\'t available"; signed out, a radio\'s page offers sign-in', async ({ page }) => {
	// 9003 "Covert radio" is heard on hidden 1003's calls alone (the fixture).
	await page.goto('/units/9003');
	await expect(page.getByRole('heading', { level: 1, name: "This unit isn't available" })).toBeVisible();
	await expect(page.getByText('Covert radio')).toHaveCount(0);
	// 2001 is heard on public calls and has no alias.
	await page.goto('/units/2001');
	await expect(page.getByRole('heading', { level: 1, name: 'Unit 2001' })).toBeVisible();
	await expect(page.getByText('Sign in to suggest an alias. An admin reviews every suggestion.')).toBeVisible();
	await expect(page.getByRole('region', { name: 'Know what this radio is?' }).getByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/auth/signin?return=%2Funits%2F2001');
	// 5150 shows by its range's alias.
	await page.goto('/units/5150');
	await expect(page.getByText('Its calls show it as Portables, from a range of radios.')).toBeVisible();
	// Recent calls links every unit to its page.
	await page.goto('/recent');
	await expect(page.locator('a.unit').first()).toHaveAttribute('href', /^\/units\/\d+$/);
});

for (const look of looks) {
	for (const theme of themes) {
		for (const width of widths) {
			test(`axe: a radio's page, a suggestion, My requests and Alias requests, ${look}, ${theme}, ${width}px`, async ({ page, context, baseURL, browser }) => {
				test.setTimeout(180_000);
				const tag = `${look}-${theme}-${width}`;
				// A listener of the test's own, asking about 2002 (bare, public).
				const sam = newPerson('axe');
				const lc = await browser.newContext({ viewport: { width, height: 900 } });
				await saveLook(lc, baseURL!, look, theme);
				const l = await lc.newPage();
				await ownLook(l);
				expect(await signInAsPerson(l, sam.key)).toBe(true);
				await l.goto('/units/2002');
				await expect(l.getByRole('heading', { level: 1, name: 'Unit 2002' })).toBeVisible();
				await inLook(l, look, theme);
				await axe(l, width);
				await shot(l, `alias-unit-listener-${tag}`);
				await l.getByRole('button', { name: 'Suggest an alias' }).click();
				await l.getByRole('textbox', { name: /^Alias/ }).fill(`Engine ${look} ${theme} ${width}`);
				await l.getByLabel('Note for the admins').fill('Made-up note for the check.');
				await axe(l, width);
				await shot(l, `alias-unit-form-${tag}`);
				await l.getByRole('button', { name: 'Send request' }).click();
				await expect(l.getByTestId('alias-request').getByTestId('request-status')).toHaveText('Waiting');
				await axe(l, width);
				await shot(l, `alias-unit-waiting-${tag}`);
				await l.goto('/requests');
				await expect(l.getByRole('heading', { level: 1, name: 'My requests' })).toBeVisible();
				await expect(l.getByTestId('alias-request').first()).toBeVisible();
				await inLook(l, look, theme);
				await axe(l, width);
				await shot(l, `alias-my-requests-${tag}`);
				// Withdrawn again, so the page's next run starts afresh.
				await l.getByRole('button', { name: 'Withdraw: request for 2002' }).click();
				await l.getByRole('button', { name: 'Withdraw', exact: true }).click();
				await expect(l.getByText('Request withdrawn.')).toBeVisible();
				await lc.close();

				await saveLook(context, baseURL!, look, theme);
				await ownLook(page);
				await signIn(page, 'admin');
				await page.setViewportSize({ width, height: 900 });
				await page.goto('/admin/requests');
				await expect(page.getByRole('heading', { level: 1, name: 'Alias requests' })).toBeVisible();
				await page.getByRole('button', { name: 'Recently closed' }).click();
				await expect(page.getByTestId('alias-request').first()).toBeVisible();
				await inLook(page, look, theme);
				await axe(page, width);
				await shot(page, `alias-review-closed-${tag}`);
				await page.goto('/units/5001');
				await expect(page.getByRole('heading', { level: 1, name: 'Engine 1' })).toBeVisible();
				await expect(page.getByRole('heading', { level: 3, name: 'History' })).toBeVisible();
				await inLook(page, look, theme);
				await axe(page, width);
				await shot(page, `alias-unit-admin-${tag}`);
			});
		}
	}
}
