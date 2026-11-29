// An LED's colour on its own, with no browser (SPEC.md R22; ADR 0062):
// web/src/lib/led.ts, which draws a preset by its name (ArchiveUx's
// data-led) and any hex colour in the one of the server's four that is the
// page's look and theme. The server works the four out (internal/led); the
// fixed examples here are its, for a dark navy and a pale yellow.
import { test, expect } from '@playwright/test';
import { ledFill, ledName, ledOfForm, ledProblem, lit, type HasLed } from '../src/lib/led.ts';

test.beforeEach(() => test.skip(test.info().project.name !== 'chromium', 'no browser: once is enough'));

const navy: HasLed = {
	led_colour: '#1b2a4a',
	led: { harbour: { light: '#1b2a4a', dark: '#476dbc' }, console: { light: '#1b2a4a', dark: '#4369b9' } }
};
const yellow: HasLed = {
	led_colour: '#fff4b0',
	led: { harbour: { light: '#a08900', dark: '#fff4b0' }, console: { light: '#a18a00', dark: '#fff4b0' } }
};

test("a hex colour is drawn in the server's colour for the page's look and theme", () => {
	expect(ledFill(navy, { look: 'harbour', dark: false })).toBe('#1b2a4a');
	expect(ledFill(navy, { look: 'harbour', dark: true })).toBe('#476dbc');
	expect(ledFill(navy, { look: 'console', dark: true })).toBe('#4369b9');
	expect(ledFill(yellow, { look: 'harbour', dark: false })).toBe('#a08900');
	expect(ledFill(yellow, { look: 'console', dark: false })).toBe('#a18a00');
	expect(ledFill(yellow, { look: 'console', dark: true })).toBe('#fff4b0');
	expect(ledName(navy)).toBeUndefined();
	expect(lit(navy)).toBe(true);
});

test('a preset is drawn by ArchiveUx, by its name; none and unset draw nothing', () => {
	const red: HasLed = { led_colour: 'red', led: { harbour: { light: '#c8302b', dark: '#ff6b61' }, console: { light: '#c8302b', dark: '#ff6b61' } } };
	expect(ledName(red)).toBe('red');
	expect(ledFill(red, { look: 'harbour', dark: true })).toBeUndefined();
	for (const t of [{ led_colour: 'none', led: null }, { led_colour: null }, {}, undefined]) {
		expect(lit(t)).toBe(false);
		expect(ledName(t)).toBeUndefined();
		expect(ledFill(t, { look: 'harbour', dark: false })).toBeUndefined();
	}
	// A hex colour from a server that doesn't send its four isn't guessed at.
	expect(lit({ led_colour: '#1b2a4a' })).toBe(false);
});

test('the field takes a hex colour in either case, a preset, none or nothing', () => {
	for (const ok of ['', ' ', 'none', 'red', 'Pink', '#1b2a4a', '#FFF4B0', ' #abcdef ']) expect(ledProblem(ok), ok).toBeUndefined();
	for (const bad of ['#fff', '1b2a4a', '#1b2a4g', '#1b2a4a00', 'navy', 'rgb(1, 2, 3)']) expect(ledProblem(bad), bad).toMatch(/#1b2a4a/);
	expect(ledOfForm('')).toBeNull();
	expect(ledOfForm(' #FFF4B0 ')).toBe('#fff4b0');
	expect(ledOfForm('Blue')).toBe('blue');
});
