/// <reference types="node" />
// A call's reception in Grafana (issue #235; SPEC.md R128; ADR 0073): on an
// ended call's card an admin gets "Reception in Grafana", which opens
// Grafana's Explore on Loki asking for that call's reception record, over
// its time. e2e-web.sh names a made-up Grafana (GRAFANA_URL), which nothing
// fetches from. Listeners, signed in or not, see nothing of it, and nobody
// does when the deployment names no Grafana (the admin API's answer, changed
// in the browser) or while the call is in progress. Against the binary with
// the fixture's made-up archive: A17's call (1001, unit 2099) and the one in
// progress (1002, unit 3002).
import { expect, test, type Page } from '@playwright/test';
import { axe, inLook, ownLook, saveLook, shot, signIn } from './admin.ts';

const GRAFANA = 'https://grafana.example.test';
const linkOf = (page: Page) => page.locator('.card').getByRole('link', { name: 'Reception in Grafana' });

/** The one call a unit was heard on, as the API gives it. */
async function callOf(page: Page, unit: number): Promise<{ id: string; started_at: string; duration_ms?: number; in_progress?: boolean }> {
	return page.evaluate(async (u) => (await (await fetch(`/api/v1/recent-calls?unit=${u}`)).json()).calls[0], unit);
}

/** The card is shown, with its talkgroup's name. */
async function opened(page: Page, id: string, name: string) {
	await page.goto(`/calls/${id}`);
	await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
}

test("an admin's ended call links to its reception in Grafana's Explore, on Loki, over its time", async ({ page }) => {
	await signIn(page, 'admin');
	const c = await callOf(page, 2099);
	await opened(page, c.id, 'Dispatch North');
	const link = linkOf(page);
	await expect(link).toBeVisible();
	await expect(link).toHaveAttribute('target', '_blank');
	await expect(link).toHaveAttribute('rel', /noopener/);
	const url = new URL((await link.getAttribute('href'))!);
	expect(url.origin + url.pathname).toBe(`${GRAFANA}/explore`);
	const panes = JSON.parse(url.searchParams.get('panes')!);
	expect(panes.a.datasource).toBe('loki');
	expect(panes.a.queries).toEqual([
		{ refId: 'A', datasource: { type: 'loki', uid: 'loki' }, expr: `{service_name="radioarchive"} | radioarchive_call_id="${c.id}"`, queryType: 'range', editorMode: 'code' }
	]);
	const start = Date.parse(c.started_at);
	expect(Number(panes.a.range.from)).toBe(start - 5 * 60_000);
	expect(Number(panes.a.range.to)).toBe(start + (c.duration_ms ?? 0) + 30 * 60_000);
});

test('no link while the call is in progress: its record comes when it ends', async ({ page }) => {
	await signIn(page, 'admin');
	const c = await callOf(page, 3002);
	expect(c.in_progress).toBe(true);
	await opened(page, c.id, 'Fireground 41');
	await expect(page.locator('.card .progress')).toHaveText('In progress');
	await expect(linkOf(page)).toHaveCount(0);
});

test('a listener, signed in or not, sees nothing of it, and the page never asks the admin API', async ({ page }) => {
	const asked: string[] = [];
	page.on('request', (r) => {
		if (new URL(r.url()).pathname.startsWith('/api/v1/admin')) asked.push(r.url());
	});
	await page.goto('/');
	const c = await callOf(page, 2099);
	await opened(page, c.id, 'Dispatch North');
	await expect(page.locator('.card').getByRole('button', { name: /^Play: Dispatch North/ })).toBeVisible();
	await expect(linkOf(page)).toHaveCount(0);
	await expect(page.getByText('Grafana')).toHaveCount(0);

	await signIn(page, 'listener');
	await opened(page, c.id, 'Dispatch North');
	await expect(page.getByRole('button', { name: 'Account menu, Fixture Listener' })).toBeVisible();
	await expect(linkOf(page)).toHaveCount(0);
	await expect(page.getByText('Grafana')).toHaveCount(0);
	expect(asked).toEqual([]);
});

test('with no GRAFANA_URL, an admin sees no link either', async ({ page }) => {
	await signIn(page, 'admin');
	// The admin API's answer without Grafana, as a deployment without it gives.
	await page.route(
		(url) => url.pathname === '/api/v1/admin/me',
		async (route) => {
			const r = await route.fetch();
			const body = (await r.json()) as Record<string, unknown>;
			delete body.grafana;
			await route.fulfill({ response: r, json: body });
		}
	);
	const c = await callOf(page, 2099);
	await opened(page, c.id, 'Dispatch North');
	await expect(page.locator('.card').getByRole('button', { name: /^Play: Dispatch North/ })).toBeVisible();
	// The answer has come, and there's still no link.
	await expect.poll(() => page.evaluate(async () => (await (await fetch('/api/v1/admin/me')).json()).grafana)).toBeUndefined();
	await expect(linkOf(page)).toHaveCount(0);
});

for (const look of ['harbour', 'console'] as const)
	for (const theme of ['light', 'dark'] as const)
		for (const width of [375, 1280] as const)
			test(`axe: an admin's call with its reception link, ${look}, ${theme}, ${width}px`, async ({ page, context, baseURL }) => {
				await saveLook(context, baseURL!, look, theme);
				await ownLook(page);
				await signIn(page, 'admin');
				await page.setViewportSize({ width, height: 900 });
				const c = await callOf(page, 2099);
				await opened(page, c.id, 'Dispatch North');
				await expect(linkOf(page)).toBeVisible();
				await inLook(page, look, theme);
				await axe(page, width);
				await shot(page, `reception-${look}-${theme}-${width}`);
			});
