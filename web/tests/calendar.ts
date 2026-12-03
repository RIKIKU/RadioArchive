// The Dates calendar's month grid (issue #203): ArchiveUx's DateRange lets
// a month be picked only between the firstPage and lastPage a page gives
// it, so a page that gives none greys every month out. Shared by the Recent
// calls and Audit log tests.
import { expect, type Page } from '@playwright/test';

const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];

/** Last month's 15th on the deployment's clock (zone), as YYYY-MM-DD. */
export function lastMonths15th(zone: string, now = new Date()): string {
	const today = new Intl.DateTimeFormat('en-CA', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(now);
	const [y, m] = today.split('-').map(Number);
	const [ly, lm] = m === 1 ? [y - 1, 12] : [y, m - 1];
	return `${ly}-${String(lm).padStart(2, '0')}-15`;
}

/**
 * With the calendar open on this month, picks day (last month's) from the
 * month grid: the title opens this year's months, the arrow goes back a
 * year when last month was in it, and last month, which can be picked,
 * opens its days. day is picked as From and To, and the calendar closed.
 */
export async function pickFromMonths(page: Page, day: string) {
	const calendar = page.getByRole('dialog', { name: 'Choose dates' });
	const [y, m] = day.split('-').map(Number);
	const title = calendar.getByRole('heading').getByRole('button');
	const thisYear = Number((await title.innerText()).slice(-4));
	await title.click();
	await expect(calendar.getByRole('heading')).toHaveText(String(thisYear));
	if (y !== thisYear) await calendar.getByRole('button', { name: 'Previous year' }).click();
	const month = calendar.getByRole('gridcell', { name: new RegExp(`\\b${MONTHS[m - 1]} ${y}$`) });
	await expect(month).toBeVisible();
	await expect(month).not.toHaveAttribute('aria-disabled', 'true');
	await month.click();
	await expect(title).toHaveText(`${MONTHS[m - 1]} ${y}`);
	const cell = calendar.locator(`[data-day="${day}"]`);
	await cell.click();
	await cell.click();
	await calendar.getByRole('button', { name: 'Done' }).click();
	await expect(calendar).toBeHidden();
}
