// How many alias requests wait for review (R135; ADR 0077), for an admin's
// menu: a count on Alias requests, as PagerArchive's Admin link has one.
// Asked when an admin's page opens, every minute, and after a review.
import { admin, type Answer } from '#lib/admin/api.ts';

class Waiting {
	n = $state(0);
}

export const waiting = new Waiting();

/** Asks the count again; nothing changes if it can't be read. */
export function refreshWaiting(): void {
	void admin<{ waiting: number }>('GET', '/alias-requests/count').then((a: Answer<{ waiting: number }>) => {
		if (a.access === 'open' && a.body) waiting.n = a.body.waiting;
	});
}
