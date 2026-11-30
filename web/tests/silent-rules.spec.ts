// The silent sign-in check's decision on its own, with no browser (SPEC.md
// R103; ADR 0066): web/src/lib/account/silent.ts. The hop itself, against
// a real Authentik, is in signin-tests/silent.spec.ts.
import { test, expect } from '@playwright/test';
import { hopURL, mark, mayCheck, SILENT_COOKIE, type Where } from '../src/lib/account/silent.ts';

test.beforeEach(() => test.skip(test.info().project.name !== 'chromium', 'no browser: once is enough'));

const first: Where = { combined: true, cookie: 'look=console; radioarchive.x=1', pathname: '/', search: '?fireground=508&fireground=540' };

test("beside PagerArchive, a browser session's first page checks", () => {
	expect(mayCheck(first)).toBe(true);
	expect(mayCheck({ ...first, pathname: '/recent', search: '' })).toBe(true);
	expect(mayCheck({ ...first, pathname: '/calls/42', search: '' })).toBe(true);
});

test('standalone never checks', () => {
	expect(mayCheck({ ...first, combined: false })).toBe(false);
});

test('once a browser session: the marker cookie stops a second check', () => {
	expect(mayCheck({ ...first, cookie: `look=console; ${SILENT_COOKIE}=1` })).toBe(false);
	expect(mayCheck({ ...first, cookie: `${SILENT_COOKIE}=1` })).toBe(false);
	// Another cookie whose name only starts the same is not the marker.
	expect(mayCheck({ ...first, cookie: `${SILENT_COOKIE}x=1` })).toBe(true);
});

test("never on the server's hops, the API or the well-known paths", () => {
	for (const pathname of ['/auth', '/auth/signin', '/auth/callback', '/api/v1/account', '/.well-known/assetlinks.json']) {
		expect(mayCheck({ ...first, pathname }), pathname).toBe(false);
	}
	expect(mayCheck({ ...first, pathname: '/authors' })).toBe(true);
});

test('never over a sign-in or sign-out that just came back', () => {
	for (const search of ['?signin=failed', '?signin=disabled', '?signin=unavailable', '?signin=not_pagerarchive', '?signed_out=1', '?signed_out=1&authentik=unreachable']) {
		expect(mayCheck({ ...first, search }), search).toBe(false);
	}
});

/** A document whose cookies are kept, or, blocked, dropped. */
function doc(keeps: boolean) {
	let jar = '';
	return {
		get cookie() {
			return jar;
		},
		set cookie(v: string) {
			if (keeps) jar = v.split(';')[0];
		}
	};
}

test('the marker counts only if the browser kept it: blocked cookies mean no hop, so no loop', () => {
	const kept = doc(true);
	expect(mark(kept, true)).toBe(true);
	expect(kept.cookie).toBe(`${SILENT_COOKIE}=1`);
	expect(mark(doc(false), true)).toBe(false);
	const throws = {
		get cookie(): string {
			throw new Error('SecurityError');
		},
		set cookie(_: string) {
			throw new Error('SecurityError');
		}
	};
	expect(mark(throws, false)).toBe(false);
});

test('the hop keeps the whole address, parameters and all', () => {
	const u = new URL(hopURL('/', '?fireground=508&fireground=540', '#x'), 'https://radio.example.test');
	expect(u.pathname).toBe('/auth/signin');
	expect(u.searchParams.get('silent')).toBe('1');
	expect(u.searchParams.get('return')).toBe('/?fireground=508&fireground=540#x');
});
