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
 * A new made-up active user in Authentik, as a sign-up or PagerArchive's
 * invitation leaves one, made with the run's admin token
 * (RA_AUTHENTIK_ADMIN_TOKEN), with passwordOf(email), and in group if
 * named: PagerArchive's users' group, which scripts/ci/e2e-signin.sh makes.
 */
export async function makeUser(request: APIRequestContext, who: string, group?: string): Promise<string> {
	const token = process.env.RA_AUTHENTIK_ADMIN_TOKEN;
	expect(token, 'RA_AUTHENTIK_ADMIN_TOKEN').toBeTruthy();
	const api = async (method: 'GET' | 'POST', path: string, data?: object) => {
		const r = await request.fetch(`${process.env.RA_AUTHENTIK_URL}/api/v3/${path}`, { method, data, headers: { Authorization: `Bearer ${token}` } });
		expect(r.ok(), `${method} ${path}: ${r.status()}`).toBe(true);
		return r.status() === 204 ? undefined : await r.json();
	};
	const email = address(who);
	const user = (await api('POST', 'core/users/', {
		username: email.toLowerCase(), email, name: 'Made Up Listener', path: 'users/radioarchive', is_active: true, type: 'internal',
		attributes: { email_proven: email }
	})) as { pk: number };
	await api('POST', `core/users/${user.pk}/set_password/`, { password: passwordOf(email) });
	if (group) {
		const found = (await api('GET', `core/groups/?name=${encodeURIComponent(group)}`)) as { results: { pk: string }[] };
		expect(found.results.length, `the group ${group}`).toBe(1);
		await api('POST', `core/groups/${found.results[0].pk}/add_user/`, { pk: user.pk });
	}
	return email;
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

