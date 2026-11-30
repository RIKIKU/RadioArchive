/// <reference types="node" />
// Authentik's side of the sign-in tests (signin-tests, silent-tests): its
// flow pages answered as a person would, and the sign-up codes Mailpit
// catches. Every account is made up and new for its test.
import { expect, type APIRequestContext, type Page } from '@playwright/test';

export const MAILPIT = process.env.RA_MAILPIT_URL ?? 'http://localhost:8025';

/** A new made-up address for each account. */
export const address = (who: string) => `${who}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}@example.test`;
export const passwordOf = (email: string) => `correct horse ${email.split('@')[0]} staple`;

/**
 * The text of the newest email to address after since. Authentik's worker
 * sends it from its queue, so it can take a while.
 */
export async function mail(request: APIRequestContext, to: string, since: Date): Promise<string> {
	const deadline = Date.now() + 60_000;
	let seen: { ID: string; Created: string; Subject: string }[] = [];
	while (Date.now() < deadline) {
		const res = await request.get(`${MAILPIT}/api/v1/search`, { params: { query: `to:"${to}"` } });
		seen = ((await res.json()) as { messages: typeof seen }).messages;
		const m = seen.find((m) => new Date(m.Created) > since);
		if (m) return ((await (await request.get(`${MAILPIT}/api/v1/message/${m.ID}`)).json()) as { Text: string }).Text;
		await new Promise((r) => setTimeout(r, 500));
	}
	throw new Error(`no email to ${to} within 60 s; the catcher had ${seen.length} for that address`);
}

/**
 * Answers one of Authentik's flow pages. The page redraws while its loading
 * overlay is up, which empties a field filled in before that.
 */
export async function answer(page: Page, fields: Record<string, string>) {
	const first = page.locator(`input[name="${Object.keys(fields)[0]}"]`);
	await expect(first).toBeVisible({ timeout: 60_000 });
	await expect(page.locator('ak-loading-overlay')).toHaveCount(0, { timeout: 30_000 });
	for (const [name, value] of Object.entries(fields)) await page.locator(`input[name="${name}"]`).fill(value);
	await page.locator('button[type="submit"]').click();
}

