// The silent sign-in check (SPEC.md R103; ADR 0066). Beside PagerArchive,
// the first page of a browser session asks Authentik, with a top-level
// prompt=none hop, whether the listener is signed in there already. With
// an Authentik session they come back signed in; without one, signed out,
// with no prompt. Either way they come back to the very address they
// opened, with its parameters, so a fireground link still adds its
// channels, once, after the hop.
//
// No loops: the page first writes a session cookie, ra_silent, and hops
// only if it reads the cookie back. A browser that blocks the radio's
// cookies so never hops, and one that keeps them hops once a session. The
// server can't tell which browser kept a cookie, which is why the page,
// not the server, starts it.

/** The marker cookie: set for the browser session (no expiry). */
export const SILENT_COOKIE = 'ra_silent';

/** Where the page never starts the check: the server's own hops and the API. */
const NEVER = ['/auth', '/api', '/.well-known'];

/** A sign-in or sign-out just came back: its notice is shown, never a check over it. */
const RETURNS = ['signin', 'signed_out'];

export interface Where {
	/** PAGERARCHIVE_URL is set (the page's data-pagerarchive-url). */
	combined: boolean;
	/** The page's document.cookie. */
	cookie: string;
	pathname: string;
	search: string;
}

function hasCookie(cookie: string, name: string): boolean {
	return cookie.split(';').some((c) => c.trim().split('=')[0] === name);
}

/**
 * Whether this page may check, before anyone knows who's signed in: beside
 * PagerArchive, on a page, with no check yet this browser session.
 */
export function mayCheck(w: Where): boolean {
	if (!w.combined || hasCookie(w.cookie, SILENT_COOKIE)) return false;
	if (NEVER.some((p) => w.pathname === p || w.pathname.startsWith(p + '/'))) return false;
	const q = new URLSearchParams(w.search);
	return !RETURNS.some((k) => q.has(k));
}

/**
 * Writes the marker and reads it back: true only if the browser kept it,
 * so a check can't come round again.
 */
export function mark(doc: { cookie: string }, secure: boolean): boolean {
	try {
		doc.cookie = `${SILENT_COOKIE}=1; Path=/; SameSite=Lax${secure ? '; Secure' : ''}`;
		return hasCookie(doc.cookie, SILENT_COOKIE);
	} catch {
		// Cookies are off for the page (a sandbox): no check.
		return false;
	}
}

/** The hop: the server's sign-in, silent, back to this address. */
export function hopURL(pathname: string, search: string, hash: string): string {
	return `/auth/signin?silent=1&return=${encodeURIComponent(pathname + search + hash)}`;
}
