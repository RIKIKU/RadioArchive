// The days a date picker offers (issue #203): ArchiveUx's DateRange lets a
// month or year be picked only between its firstPage and lastPage, so a
// page gives it today, on the deployment's clock, and the oldest day
// anything kept for `days` days can be on. Retention deletes a thing at the
// first nightly run after it is `days` old (ADR 0005), so the oldest kept
// can be a day older than that. Not knowing the period, only today's year.
import { isoDate } from 'archiveux/dates.js';

const DAY = 24 * 60 * 60 * 1000;

export function keptPages(days: number | undefined, timeZone: string, now = Date.now()): { firstPage: string; lastPage: string } {
	const lastPage = isoDate(new Date(now).toISOString(), timeZone);
	if (!days || days < 1) return { firstPage: lastPage, lastPage };
	return { firstPage: isoDate(new Date(now - (days + 1) * DAY).toISOString(), timeZone), lastPage };
}
