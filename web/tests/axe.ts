// axe's checks of the page as it rests (issue #181). A click leaves the
// pointer where it was, so on the next page whatever sits under it is
// hovered, and its tooltip fades in. Firefox applies that hover once the new
// page is laid out, so axe could start while a tooltip was part-way through
// its fade and report the tooltip's own half-transparent text as failing
// contrast. Shown in full, the tooltip passes: that's what a reader sees.
// So before axe runs, the pointer goes to the page's corner and every
// tooltip has settled: none hovered, none fading. A tooltip shown because
// its control has focus stays, shown in full, and is checked.
import { expect, type Page } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';

const WCAG21AA = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'];

/**
 * axe's results for the page. `hold` leaves the pointer where the test put
 * it, for a test that hovers something on purpose (a notice held while it's
 * checked); its tooltips still settle first.
 */
export async function analyze(page: Page, { tags = WCAG21AA, hold = false }: { tags?: string[]; hold?: boolean } = {}) {
	if (!hold) await page.mouse.move(0, 0);
	await expect
		.poll(
			() =>
				page.evaluate(
					(hold) =>
						[...document.querySelectorAll('.has-tip')].filter(
							(t) => (!hold && t.matches(':hover')) || [...t.querySelectorAll(':scope > .tooltip')].some((tip) => tip.getAnimations().length > 0)
						).length,
					hold
				),
			{ message: 'a tooltip is still hovered or fading' }
		)
		.toBe(0);
	return new AxeBuilder({ page }).withTags(tags).analyze();
}
