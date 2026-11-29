/// <reference types="node" />
// A patched call's name (SPEC.md R16, R45; ADR 0060) with the whole stack:
// the fake recorder sends a call recorded on 1001 Dispatch North, patched
// with 1002 Fireground 41, as a Motorola patch is granted on its
// supergroup. A listener with only 1002 in their set sees it named
// Fireground 41, patched with Dispatch North, in the now-playing display,
// the dock's Avoid, the Recent calls row and its replay; the call's own
// page, with no set to go by, names it Dispatch North, patched with
// Fireground 41. The name rules on their own are patch-rules.spec.ts's.
//
// scripts/ci/e2e-web.sh runs these with the playback tests, one at a time.
import { test, expect, type Page } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { display, dock, firstOf, listen, playedFrom, sendCalls, seconds, stopListening, waiting } from './live.ts';

const height = async (page: Page) => (await display(page).boundingBox())!.height;

async function axe(page: Page, what: string) {
	for (const theme of ['light', 'dark']) {
		await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);
		const results = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
		expect(results.violations, `${what}, ${theme}`).toEqual([]);
	}
}

/** The pull request's screenshots (RA_SHOTS names a folder): the screen as it is, light and dark. */
async function shots(page: Page, name: string) {
	if (!process.env.RA_SHOTS || test.info().project.name !== 'chromium') return;
	await page.mouse.move(0, 0);
	for (const theme of ['light', 'dark']) {
		await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);
		await page.screenshot({ path: `${process.env.RA_SHOTS}/${name}-${theme}-${page.viewportSize()!.width}.png` });
	}
	await page.evaluate(() => delete document.documentElement.dataset.theme);
}

for (const width of [1280, 375] as const)
	test(`@live ADR 0060: a patched call is named by the talkgroup in the set that made it play, patched with the other, ${width}px`, async ({ page }) => {
		test.setTimeout(3 * 60_000);
		await page.setViewportSize({ width, height: width === 375 ? 812 : 900 });
		await listen(page, 'webcodecs', [{ id: 1002 }]);
		const idle = await height(page);
		await expect(display(page).locator('.patched')).toHaveText('');

		const sending = sendCalls([{ unit: 7801, talkgroup: 1001, patched: [1002], atMs: 200, pcm: seconds(4) }]);
		const live = await firstOf(page, 7801, 'live');
		await expect(display(page).locator('.name')).toHaveText('Fireground 41');
		await expect(display(page).locator('.patched')).toHaveText('Patched with Dispatch North');
		await expect(display(page).locator('.tg')).toHaveText('TG 1002');
		// Fireground 41 has no group; Dispatch North's (North) isn't shown as its.
		await expect(display(page).locator('.where')).not.toContainText('North');
		// The line under the name is always there: the display doesn't grow.
		expect(await height(page), 'a patched call').toBeCloseTo(idle, 0);
		// Avoid would turn off the talkgroup named.
		await expect(dock(page).getByRole('button', { name: 'Avoid Fireground 41' })).toBeVisible();
		await axe(page, `a patched call, ${width} px`);
		await sending;
		await playedFrom(page, 7801);
		await waiting(page);
		// Between calls the last call stays on the display, named the same way.
		await expect(display(page).locator('.name')).toHaveText('Fireground 41');
		await shots(page, 'now-playing');
		await stopListening(page);

		// Recent calls, following the set: the row is Fireground 41's too.
		await page.goto('/recent');
		const row = page.locator(`li[data-call-id="${live.call_id}"]`);
		await expect(row.locator('.tg')).toHaveText('Fireground 41', { timeout: 20_000 });
		await expect(row.locator('.patched')).toHaveText('Patched with Dispatch North');
		await expect(row.getByRole('button', { name: /^Play: Fireground 41, / })).toBeVisible({ timeout: 20_000 });
		await row.getByRole('button', { name: /^Play: Fireground 41, / }).click();
		const replay = page.locator(`[data-replay="${live.call_id}"]`);
		await expect(replay.locator('.tg')).toHaveText('Fireground 41');
		await expect(replay.locator('.patched')).toHaveText('Patched with Dispatch North');
		await shots(page, 'recent');
		await replay.getByRole('button', { name: /^Stop/ }).click();

		// Every talkgroup: no set to go by, so its own name.
		await page.goto('/recent?talkgroups=all');
		await expect(page.locator(`li[data-call-id="${live.call_id}"] .tg`)).toHaveText('Dispatch North', { timeout: 20_000 });
		await expect(page.locator(`li[data-call-id="${live.call_id}"] .patched`)).toHaveText('Patched with Fireground 41');

		// The call's own page, from a share link: its own name, patched with the other.
		await page.goto(`/calls/${live.call_id}`);
		const card = page.locator(`article[data-call-id="${live.call_id}"]`);
		await expect(card.getByRole('heading', { level: 1 })).toHaveText('Dispatch North');
		await expect(card.locator('.patched')).toHaveText('Patched with Fireground 41');
		await shots(page, 'call-page');
		await axe(page, `a patched call's page, ${width} px`);
	});

test('@live ADR 0060: with the recorded talkgroup in the set, the call keeps its own name, patched with the other', async ({ page }) => {
	test.setTimeout(2 * 60_000);
	await listen(page, 'webcodecs', [{ id: 1002 }, { id: 1001 }]);
	const sending = sendCalls([{ unit: 7802, talkgroup: 1001, patched: [1002], atMs: 200, pcm: seconds(3) }]);
	await firstOf(page, 7802, 'live');
	await expect(display(page).locator('.name')).toHaveText('Dispatch North');
	await expect(display(page).locator('.patched')).toHaveText('Patched with Fireground 41');
	await expect(display(page).locator('.tg')).toHaveText('TG 1001');
	await sending;
	await playedFrom(page, 7802);
	// A call with no patch: nothing under the name.
	const next = sendCalls([{ unit: 7803, talkgroup: 1002, atMs: 200, pcm: seconds(2) }]);
	await firstOf(page, 7803, 'live');
	await expect(display(page).locator('.name')).toHaveText('Fireground 41');
	await expect(display(page).locator('.patched')).toHaveText('');
	await next;
	await stopListening(page);
});
