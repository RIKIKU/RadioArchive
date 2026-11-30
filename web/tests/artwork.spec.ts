/// <reference types="node" />
// Call artwork (SPEC.md R118-R123, A55, A56; issue #195, ADR 0061): the
// Artwork admin page, and the picture on the Listen page's now-playing
// display. The pictures are made up: the made-up regions and logo in
// internal/artwork/testdata, no real place's or agency's.
//
// Each changes the deployment's pictures and regions, so they're @live:
// scripts/ci/e2e-web.sh runs them one at a time. Each puts back what it
// changed.
import { test, expect, type APIRequestContext, type Page } from '@playwright/test';
import { analyze } from './axe.ts';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { signIn } from './admin.ts';
import { display, firstOf, listen, playedFrom, seconds, sendCalls, stopListening, waiting } from './live.ts';

const testdata = (name: string) => fileURLToPath(new URL(`../../internal/artwork/testdata/${name}`, import.meta.url));
const credit = 'Map data: made up for tests, CC BY 4.0';

interface CatalogueArtwork {
	url: string;
	dark_url: string;
	alt: string;
	credit: string | null;
}

async function artworkOf(request: APIRequestContext, id: number): Promise<CatalogueArtwork> {
	const c = (await (await request.get('/api/v1/catalogue')).json()) as { talkgroups: { id: number; artwork: CatalogueArtwork }[] };
	return c.talkgroups.find((t) => t.id === id)!.artwork;
}

async function axe(page: Page, what: string) {
	for (const theme of ['light', 'dark']) {
		await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);
		const results = await analyze(page);
		expect(results.violations, `${what}, ${theme}`).toEqual([]);
		expect(await page.evaluate(() => document.documentElement.scrollWidth), `${what}: no sideways scroll`).toBeLessThanOrEqual(page.viewportSize()!.width);
	}
	await page.evaluate(() => delete document.documentElement.dataset.theme);
}

/** Puts the pictures and regions back as they were: none. */
async function putBack(request: APIRequestContext) {
	const groups = (await (await request.get('/api/v1/admin/groups')).json()) as { id: number; artwork?: string }[];
	for (const g of groups) if (g.artwork) await request.delete(`/api/v1/admin/groups/${g.id}/artwork`);
	for (const id of [1001, 1002]) await request.delete(`/api/v1/admin/systems/1/talkgroups/${id}/artwork`);
	await request.delete('/api/v1/admin/regions');
	await request.patch('/api/v1/admin/regions', { data: { credit: '' } });
}

/** Whether an image on the page has loaded. */
const loaded = (page: Page, selector: string) =>
	expect.poll(() => page.locator(selector).first().evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0), { timeout: 10_000 }).toBe(true);

for (const width of [1280, 375] as const)
	test(`@live A55: the Artwork page's guidance, regions and credit, a talkgroup's picture on the car's card, an agency's logo and a suggestion, ${width}px`, async ({ page }) => {
		test.setTimeout(4 * 60_000);
		await page.setViewportSize({ width, height: 900 });
		await signIn(page, 'admin');
		try {
			await page.goto('/admin/artwork');
			await expect(page.getByRole('heading', { level: 1, name: 'Artwork' })).toBeVisible();
			await expect(page.locator('#picture-guide')).toContainText('Square, at least 512 × 512 px');
			await expect(page.locator('#picture-guide')).toContainText('a PNG or SVG with a clear background');

			// The regions: the property that names them, read in the browser, then the upload.
			await page.getByLabel('GeoJSON file').setInputFiles(testdata('regions.geojson'));
			await expect(page.getByLabel('Name each region by')).toHaveValue('district');
			await page.getByRole('button', { name: 'Upload the regions' }).click();
			await expect(page.getByRole('status').filter({ hasText: 'Uploaded 9 regions, named by district.' })).toBeVisible();
			await expect(page.getByRole('list', { name: "Regions' maps" }).getByRole('img')).toHaveCount(9);
			await loaded(page, 'img[alt="Map of District 5"]');
			await page.getByLabel("The data's credit").fill(credit);
			await page.getByRole('button', { name: 'Save the credit' }).click();
			await expect(page.getByRole('status').filter({ hasText: 'Saved the credit.' })).toBeVisible();

			// A talkgroup: its agency's initials first, then its region's map, its own picture, and its map again.
			await page.getByLabel('Find a talkgroup').fill('1001');
			await page.getByRole('list', { name: 'Talkgroups found' }).getByRole('button', { name: /^1001 DISP N/ }).click();
			await expect(page.getByRole('heading', { level: 3, name: '1001 DISP N, Dispatch North' })).toBeFocused();
			await expect(page.locator('.from')).toContainText("Showing its agency's initials.");
			await expect(page.locator('figure.car figcaption')).toContainText('Dispatch North');
			await loaded(page, 'figure.car img');
			await page.getByLabel('Region', { exact: true }).selectOption('District 5');
			await page.getByRole('button', { name: 'Save the region' }).click();
			await expect(page.locator('.from')).toContainText("Showing its region's map. The map of its region, District 5.");
			await expect(page.locator('.controls')).toContainText(`Credit shown with it: ${credit}`);
			await page.locator('#own-file').setInputFiles(testdata('logo.svg'));
			await page.getByRole('button', { name: 'Upload', exact: true }).click();
			await expect(page.getByRole('status').filter({ hasText: 'Uploaded: kept as a 1024 px square.' })).toBeVisible();
			await expect(page.locator('.from')).toContainText('Showing its own picture.');
			await loaded(page, 'figure.car img');
			await axe(page, `the Artwork page with a talkgroup open, ${width} px`);
			await page.getByRole('button', { name: 'Remove its own picture' }).click();
			await expect(page.locator('.from')).toContainText("Showing its region's map.");

			// The public catalogue gives 1001 its map, with the credit, served for good.
			const art = await artworkOf(page.request, 1001);
			expect(art.alt).toBe('Map of District 5');
			expect(art.credit).toBe(credit);
			expect(art.url).not.toBe(art.dark_url);
			const r = await page.request.get(art.url);
			expect(r.status()).toBe(200);
			expect(r.headers()['content-type']).toBe('image/png');
			expect(r.headers()['cache-control']).toBe('private, max-age=31536000, immutable');

			// An agency's logo.
			await page.getByLabel('North', { exact: true }).setInputFiles(testdata('logo.svg'));
			await page.getByRole('button', { name: "Upload North's picture" }).click();
			await expect(page.getByRole('status').filter({ hasText: "Uploaded North's picture" })).toBeVisible();
			await loaded(page, `img[alt="North's picture"]`);

			// A suggestion (the list made up here; using it is the real admin API's): one talkgroup at a time.
			await page.route('**/api/v1/admin/regions/suggestions', (route) =>
				route.fulfill({ json: [{ system_id: 1, talkgroup_id: 1002, label: 'FG 41', name: 'Fireground 41', state: 'public', region: 'District 8', why: 'made up' }] })
			);
			await page.reload();
			await expect(page.getByText('an agency with no maps gets none')).toBeVisible();
			const shots = process.env.RA_SHOTS && test.info().project.name === 'chromium' ? process.env.RA_SHOTS : '';
			if (shots) {
				await page.getByRole('heading', { name: 'Suggested regions' }).scrollIntoViewIfNeeded();
				await page.screenshot({ path: `${shots}/suggestions-${width}.png` });
			}
			await page.getByRole('button', { name: 'Use District 8 for 1002 FG 41, Fireground 41' }).click();
			await expect(page.getByRole('status').filter({ hasText: '1002 FG 41, Fireground 41 is in District 8.' })).toBeVisible();
			await page.unroute('**/api/v1/admin/regions/suggestions');
			expect((await artworkOf(page.request, 1002)).alt).toBe('Map of District 8');
			await axe(page, `the Artwork page, ${width} px`);

			// Removing every region asks first.
			await page.getByRole('button', { name: 'Remove every region' }).click();
			await page.getByRole('button', { name: 'Remove the regions' }).click();
			await expect(page.getByRole('status').filter({ hasText: 'Removed every region' })).toBeVisible();
			expect((await artworkOf(page.request, 1002)).alt).toBe('');
		} finally {
			await putBack(page.request);
		}
	});

test('@live A56, R113: the now-playing display shows the call picture, small, in the page theme, with a map credit, its height unchanged', async ({ page, browser }) => {
	test.setTimeout(3 * 60_000);
	const admin = await browser.newContext();
	const ap = await admin.newPage();
	await signIn(ap, 'admin');
	try {
		expect((await ap.request.put('/api/v1/admin/regions', { data: readFileSync(testdata('regions.geojson')) })).status()).toBe(200);
		expect((await ap.request.patch('/api/v1/admin/regions', { data: { credit } })).status()).toBe(200);
		expect((await ap.request.patch('/api/v1/admin/systems/1/talkgroups/1001', { data: { region: 'District 5' } })).status()).toBe(200);
		const art = await artworkOf(page.request, 1001);

		await page.setViewportSize({ width: 375, height: 812 });
		await page.goto('/');
		await expect(display(page)).toHaveAttribute('data-state', 'idle');
		await expect(display(page).locator('.art')).toHaveAttribute('data-art', 'empty');
		const idle = (await display(page).boundingBox())!.height;

		await listen(page);
		const sending = sendCalls([{ unit: 5001, atMs: 200, pcm: seconds(4) }]);
		await firstOf(page, 5001, 'live');
		await expect(display(page).locator('.name')).toHaveText('Dispatch North');
		await expect(display(page).locator('.art img')).toHaveAttribute('src', art.url);
		await expect(display(page).locator('.art img')).toHaveAttribute('alt', 'Map of District 5');
		await loaded(page, '.now-playing .art img');
		await expect(display(page).locator('.credit')).toHaveText(credit);
		expect((await display(page).boundingBox())!.height, 'with the picture').toBeCloseTo(idle, 0);
		// The art is a small square beside the name.
		const box = (await display(page).locator('.art').boundingBox())!;
		expect(Math.abs(box.width - box.height)).toBeLessThanOrEqual(1);
		expect(box.width).toBeLessThan(120);
		await page.evaluate(() => (document.documentElement.dataset.theme = 'dark'));
		await expect(display(page).locator('.art img')).toHaveAttribute('src', art.dark_url);
		await page.evaluate(() => (document.documentElement.dataset.theme = 'light'));
		await expect(display(page).locator('.art img')).toHaveAttribute('src', art.url);
		await axe(page, 'the display with a picture, 375 px');
		await sending;
		await playedFrom(page, 5001);
		await waiting(page);
		await stopListening(page);
	} finally {
		await putBack(ap.request);
		await admin.close();
	}
});

test("@live ADR 0063: a patched call shows one map of its patch's regions, and the next call, unpatched, its talkgroup's own", async ({ page, browser }) => {
	test.setTimeout(3 * 60_000);
	const admin = await browser.newContext();
	const ap = await admin.newPage();
	await signIn(ap, 'admin');
	const shots = process.env.RA_SHOTS && test.info().project.name === 'chromium' ? process.env.RA_SHOTS : '';
	try {
		expect((await ap.request.put('/api/v1/admin/regions', { data: readFileSync(testdata('regions.geojson')) })).status()).toBe(200);
		expect((await ap.request.patch('/api/v1/admin/regions', { data: { credit } })).status()).toBe(200);
		expect((await ap.request.patch('/api/v1/admin/systems/1/talkgroups/1001', { data: { region: 'District 5' } })).status()).toBe(200);
		expect((await ap.request.patch('/api/v1/admin/systems/1/talkgroups/1002', { data: { region: 'District 8' } })).status()).toBe(200);
		const own = await artworkOf(page.request, 1001);

		await page.setViewportSize({ width: 1280, height: 900 });
		await listen(page, 'webcodecs', [{ id: 1001 }]);
		const sending = sendCalls([{ unit: 7811, talkgroup: 1001, patched: [1002], atMs: 200, pcm: seconds(shots ? 12 : 4) }]);
		await firstOf(page, 7811, 'live');
		await expect(display(page).locator('.patched')).toHaveText('Patched with Fireground 41');
		const img = display(page).locator('.art img');
		// The call's own picture, not the talkgroup's from the catalogue.
		await expect(img).toHaveAttribute('alt', 'Map of District 5 and District 8');
		const light = (await img.getAttribute('src'))!;
		expect(light).toMatch(/^\/api\/v1\/artwork\/[0-9a-f]{32}$/);
		expect(light).not.toBe(own.url);
		await loaded(page, '.now-playing .art img');
		await expect(display(page).locator('.credit')).toHaveText(credit);
		await page.evaluate(() => (document.documentElement.dataset.theme = 'dark'));
		await expect(img).not.toHaveAttribute('src', light);
		const dark = (await img.getAttribute('src'))!;
		expect(dark).toMatch(/^\/api\/v1\/artwork\/[0-9a-f]{32}$/);
		expect(dark).not.toBe(own.dark_url);
		await loaded(page, '.now-playing .art img');
		if (shots)
			for (const width of [1280, 375]) {
				await page.setViewportSize({ width, height: width === 375 ? 812 : 900 });
				for (const theme of ['light', 'dark']) {
					await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);
					await loaded(page, '.now-playing .art img');
					await display(page).screenshot({ path: `${shots}/patch-map-${theme}-${width}.png` });
					await page.screenshot({ path: `${shots}/patch-map-page-${theme}-${width}.png` });
				}
			}
		await page.evaluate(() => (document.documentElement.dataset.theme = 'light'));
		await axe(page, 'the display with a patch map');
		await sending;
		await playedFrom(page, 7811);

		// Unpatched, the next call shows its talkgroup's own map again.
		const next = sendCalls([{ unit: 7812, talkgroup: 1001, atMs: 200, pcm: seconds(3) }]);
		await firstOf(page, 7812, 'live');
		await expect(display(page).locator('.patched')).toHaveText('');
		await expect(img).toHaveAttribute('src', own.url);
		await expect(img).toHaveAttribute('alt', 'Map of District 5');
		await next;
		await playedFrom(page, 7812);
		await waiting(page);
		await stopListening(page);
	} finally {
		await putBack(ap.request);
		await admin.close();
	}
});
