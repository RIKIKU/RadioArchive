// The catalogue, as the page last read it, for what's shown on every page:
// the now-playing display and the dock name a patched call by a talkgroup
// in the listening set, and say what it's patched with (ADR 0060), so they
// need the names of the patch's other talkgroups. A page that reads the
// catalogue anyway (Listen, Recent calls, a call, a conversation) shares
// what it read; on any other page (the admin pages, the basket) it's read
// once, the first time a patched call needs it. A read that fails is tried
// again the next time one does.
import { indexOf, type Catalogue, type Index } from './set.ts';

export class SharedCatalogue {
	ix: Index | undefined = $state.raw();
	#asking = false;

	/** A page has read the catalogue. */
	share(ix: Index) {
		this.ix = ix;
	}

	/** Reads the catalogue if no page has. */
	need() {
		if (this.ix || this.#asking) return;
		this.#asking = true;
		fetch('/api/v1/catalogue', { headers: { Accept: 'application/json' } })
			.then((r) => (r.ok ? (r.json() as Promise<Catalogue>) : undefined))
			.then((c) => {
				if (c && !this.ix) this.ix = indexOf(c);
			})
			.catch(() => {
				// Tried again the next time it's needed.
			})
			.finally(() => (this.#asking = false));
	}
}

let shared: SharedCatalogue | undefined;

/** The page's one shared catalogue. */
export function sharedCatalogue(): SharedCatalogue {
	shared ??= new SharedCatalogue();
	return shared;
}
