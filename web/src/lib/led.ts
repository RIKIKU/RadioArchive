// A talkgroup's LED (SPEC.md R22; ADR 0006, ADR 0062): a mark beside its
// name, never the only cue (WCAG 1.4.1). Its colour is one of ArchiveUx's
// presets, which ArchiveUx draws from data-led="<name>", or any #rrggbb,
// which the server sends as each look and theme draws it (`led`: the colour
// kept, its lightness moved only as far as 3:1 on the page needs). The page
// draws the one for its look and theme; it works nothing out itself.
//
//   <span class="led" data-led={ledName(t)} style:background={ledFill(t, page)} aria-hidden="true"></span>

export interface LedPair {
	light: string;
	dark: string;
}

/** The server's four colours: catalogue.talkgroups[].led, and the live feed's. */
export interface LedLooks {
	harbour: LedPair;
	console: LedPair;
}

/** Anything that carries an LED: a catalogue or live talkgroup, a tag, a group, a system. */
export interface HasLed {
	led_colour?: string | null;
	led?: LedLooks | null;
}

/** ArchiveUx's presets, the one-tap choices. */
export const presets = ['red', 'orange', 'yellow', 'green', 'cyan', 'blue', 'purple', 'pink'];

export const isPreset = (v: string | null | undefined): boolean => !!v && presets.includes(v);

/** #rrggbb, as the API takes it (in either case). */
export const isHex = (v: string | null | undefined): boolean => !!v && /^#[0-9a-f]{6}$/i.test(v);

/** Whether it has an LED to draw. */
export const lit = (t: HasLed | undefined | null): boolean => !!t && (isPreset(t.led_colour) || (isHex(t.led_colour) && !!t.led));

/** data-led for a preset, which ArchiveUx's .led draws; undefined otherwise. */
export const ledName = (t: HasLed | undefined | null): string | undefined => (t && isPreset(t.led_colour) ? (t.led_colour as string) : undefined);

/** An LED colour field's problem, as typed; undefined when it's fine ('' is not set). */
export function ledProblem(typed: string): string | undefined {
	const v = typed.trim().toLowerCase();
	if (v === '' || v === 'none' || isPreset(v) || isHex(v)) return undefined;
	return 'Enter a colour as # and six hex digits, such as #1b2a4a, or pick a preset.';
}

/** An LED colour field as the API takes it: null for not set, else in lower case. */
export const ledOfForm = (typed: string): string | null => (typed.trim() === '' ? null : typed.trim().toLowerCase());

/** The page's look and theme, as pageTheme() follows them. */
export interface PageLook {
	look: 'harbour' | 'console';
	dark: boolean;
}

/** The colour a hex LED is drawn in, in the page's look and theme; undefined for a preset or none. */
export function ledFill(t: HasLed | undefined | null, page: PageLook): string | undefined {
	if (!t || !isHex(t.led_colour) || !t.led) return undefined;
	const pair = t.led[page.look] ?? t.led.harbour;
	return page.dark ? pair.dark : pair.light;
}
