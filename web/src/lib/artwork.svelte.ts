// A call's picture (SPEC.md R118-R121; ADR 0061): which of a talkgroup's
// two picture URLs the page shows. A map or an initials tile is drawn in
// the app's colours for each theme; the page shows the dark one when it's
// dark, by the account menu's choice (data-theme on the root) or, with
// none, by the system's. An uploaded picture has the same URL in both.
import type { Artwork } from '#lib/listening/set.ts';

class PageTheme {
	dark = $state(false);
	/** The look, from data-look on the root (none is Harbour): an LED's
	 * colour is drawn for it (ADR 0062). */
	look: 'harbour' | 'console' = $state('harbour');
	#started = false;

	/** Starts following the page's theme and look, once. */
	start() {
		if (this.#started || typeof document === 'undefined') return;
		this.#started = true;
		const root = document.documentElement;
		const system = matchMedia('(prefers-color-scheme: dark)');
		const read = () => {
			const t = root.dataset.theme;
			this.dark = t === 'dark' || (t !== 'light' && system.matches);
			this.look = root.dataset.look === 'console' ? 'console' : 'harbour';
		};
		new MutationObserver(read).observe(root, { attributes: true, attributeFilter: ['data-theme', 'data-look'] });
		system.addEventListener('change', read);
		read();
	}
}

const theme = new PageTheme();

/** Whether the page is dark now, and its look, followed as they change. */
export function pageTheme(): PageTheme {
	theme.start();
	return theme;
}

/** The picture's URL for the page's theme. */
export const artworkURL = (a: Artwork, dark: boolean): string => (dark ? a.dark_url : a.url);
