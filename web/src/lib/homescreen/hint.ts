// Whether the install hint shows (SPEC.md R127; ADR 0071): Safari on an
// iPhone or iPad, in a tab (not from the home screen), until it's
// dismissed. The dismissal is kept in localStorage; storage that's off or
// full only means the hint may show again on the next page load.
import { mobileSafari, standalone, type Where } from './platform.ts';

export const HINT_DISMISSED_KEY = 'radioarchive.install-hint-dismissed';

function dismissed(): boolean {
	try {
		return localStorage.getItem(HINT_DISMISSED_KEY) === '1';
	} catch {
		return false;
	}
}

export const hintWanted = (w: Where): boolean => mobileSafari(w) && !standalone(w) && !dismissed();

export function dismissHint() {
	try {
		localStorage.setItem(HINT_DISMISSED_KEY, '1');
	} catch {
		// Storage switched off: it's gone for as long as the page.
	}
}
