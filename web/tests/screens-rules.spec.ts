// The home-screen app's two screens on their own, with no browser (SPEC.md
// R129; ADR 0075): web/src/lib/homescreen/screens.ts, which says when the
// screens show, which a path is, where a key in the tab row goes, and
// which screen a swipe rests on.
import { test, expect } from '@playwright/test';
import { hasScreens, offsetOf, restingOn, screenOf, tabFor } from '../src/lib/homescreen/screens.ts';

test.beforeEach(() => test.skip(test.info().project.name !== 'chromium', 'no browser: once is enough'));

test('the screens: from the home screen, at a phone width, on Live or Recent calls only', () => {
	expect(screenOf('/')).toBe('live');
	expect(screenOf('/recent')).toBe('recent');
	for (const p of ['/basket', '/calls/abc', '/conversation', '/admin/talkgroups', '/lab/iphone', '/recent/'])
		expect(screenOf(p), p).toBeUndefined();
	expect(hasScreens(true, true, '/')).toBe(true);
	expect(hasScreens(true, true, '/recent')).toBe(true);
	expect(hasScreens(true, true, '/basket')).toBe(false);
	// A browser tab, or a desktop's installed app.
	expect(hasScreens(false, true, '/')).toBe(false);
	expect(hasScreens(true, false, '/')).toBe(false);
});

test('the tab row: the arrows step and wrap, Home and End go to the ends, other keys do nothing', () => {
	expect(tabFor('ArrowRight', 'live')).toBe('recent');
	expect(tabFor('ArrowRight', 'recent')).toBe('live');
	expect(tabFor('ArrowLeft', 'live')).toBe('recent');
	expect(tabFor('ArrowLeft', 'recent')).toBe('live');
	expect(tabFor('Home', 'recent')).toBe('live');
	expect(tabFor('End', 'live')).toBe('recent');
	for (const k of ['Enter', ' ', 'Tab', 'ArrowDown', 'ArrowUp', 'a']) expect(tabFor(k, 'live'), k).toBeUndefined();
});

test('a swipe rests on the screen most in view', () => {
	expect(restingOn(0, 393)).toBe('live');
	expect(restingOn(190, 393)).toBe('live');
	expect(restingOn(200, 393)).toBe('recent');
	expect(restingOn(393, 393)).toBe('recent');
	// Past either end (a rubber band), and before the pager has a width.
	expect(restingOn(-40, 393)).toBe('live');
	expect(restingOn(900, 393)).toBe('recent');
	expect(restingOn(100, 0)).toBe('live');
	expect(offsetOf('live', 393)).toBe(0);
	expect(offsetOf('recent', 393)).toBe(393);
});
