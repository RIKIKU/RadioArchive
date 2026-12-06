// The home-screen app's two screens on a phone (SPEC.md R129; ADR 0075):
// Live and Recent calls, as the Android app has them. The rules are plain
// functions, so the browser tests can check them without a page.

/** One of the two screens, in their order: Live first, then Recent calls. */
export type Screen = 'live' | 'recent';

export const screens: readonly Screen[] = ['live', 'recent'];

/** What each screen's tab says. */
export const screenNames: Record<Screen, string> = { live: 'Live', recent: 'Recent calls' };

/** The page each screen is: Live is the Listen page, Recent calls the Recent calls page. */
export const screenPaths: Record<Screen, string> = { live: '/', recent: '/recent' };

/** The screen a path shows, or undefined for every other page (Basket, a call, the admin pages). */
export function screenOf(pathname: string): Screen | undefined {
	if (pathname === '/') return 'live';
	if (pathname === '/recent') return 'recent';
	return undefined;
}

/**
 * Whether the page has the two screens: from the home screen, at a phone's
 * width, on Live or Recent calls. A desktop's installed app and every
 * browser tab keep the site's own layout.
 */
export function hasScreens(standalone: boolean, phone: boolean, pathname: string): boolean {
	return standalone && phone && screenOf(pathname) !== undefined;
}

/**
 * The tab a key moves to in the tab row (the ARIA tabs pattern, with the
 * tab chosen as it gets the focus): the arrows step and wrap, Home and End
 * go to the ends; any other key, none.
 */
export function tabFor(key: string, from: Screen): Screen | undefined {
	const i = screens.indexOf(from);
	const n = screens.length;
	switch (key) {
		case 'ArrowRight':
			return screens[(i + 1) % n];
		case 'ArrowLeft':
			return screens[(i - 1 + n) % n];
		case 'Home':
			return screens[0];
		case 'End':
			return screens[n - 1];
		default:
			return undefined;
	}
}

/**
 * The screen a swipe has come to rest on: the one most in view, from how
 * far the pager is scrolled and how wide a screen is.
 */
export function restingOn(scrollLeft: number, width: number): Screen {
	if (width <= 0) return screens[0];
	const i = Math.min(screens.length - 1, Math.max(0, Math.round(scrollLeft / width)));
	return screens[i];
}

/** Where the pager scrolls to show a screen. */
export const offsetOf = (s: Screen, width: number): number => screens.indexOf(s) * width;
