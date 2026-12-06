// The status bar's colour in the home-screen app (SPEC.md R129; ADR 0075):
// the page's own background, so the status bar and the top bar are one
// colour in either theme and either look. Only from the home screen: a
// browser tab, a desktop's or an Android browser's toolbar, has no
// theme-color and stays as it was. The colour is read from the page as
// drawn (ArchiveUx's --bg on the body), so it follows the account menu's
// theme and look and the system's light or dark as they change.

/** Keeps a theme-color meta at the body's background. Returns its undoing. */
export function followThemeColour(doc: Document = document): () => void {
	let meta = doc.querySelector<HTMLMetaElement>('meta[name="theme-color"]');
	if (!meta) {
		meta = doc.createElement('meta');
		meta.name = 'theme-color';
		doc.head.appendChild(meta);
	}
	const m = meta;
	const set = () => {
		const colour = getComputedStyle(doc.body).backgroundColor;
		if (colour && m.content !== colour) m.content = colour;
	};
	set();
	// The theme and look are attributes on the root (look.ts); the system's
	// scheme is a media query.
	const watch = new MutationObserver(set);
	watch.observe(doc.documentElement, { attributes: true, attributeFilter: ['data-theme', 'data-look'] });
	const scheme = matchMedia('(prefers-color-scheme: dark)');
	scheme.addEventListener('change', set);
	return () => {
		watch.disconnect();
		scheme.removeEventListener('change', set);
		m.remove();
	};
}
