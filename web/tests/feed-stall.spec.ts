/// <reference types="node" />
// The live feed finds a socket gone silent (issue #241; SPEC.md R37; ADR
// 0071, 0074): one that stays open but stops delivering, with no close, as
// after a network change behind a locked phone. The server pings every
// ping_ms (LIVE_PING, short here: scripts/ci/e2e-web.sh), and the feed
// drops a socket that has heard nothing for 1.5 times that, and opens
// another as after any drop; the browser's online event and the page
// coming back to the front check at once.
//
// The page's WebSocket is wrapped: a socket can be stalled (what it
// receives is no longer delivered, as if the network had gone, while the
// server keeps it open), the next tries can throw, and the page's timers
// can be frozen, as iOS freezes a page in the background, so only the
// event can notice. They're @live: the calls after the reconnect come from
// the one recorder.
import { test, expect, type Page } from '@playwright/test';
import { bursts, display, listen, playedFrom, sendCalls, waiting } from './live.ts';

interface Wrapped {
	sockets: WebSocket[];
	/** Each socket's sets, by its index. */
	sent: { type: string; last_event_id?: number }[][];
	/** The welcome's ping_ms. */
	pingMs: number;
	pings: number;
	/** When the last message was delivered, in Unix ms. */
	lastAt: number;
	/** lastAt when the socket was stalled: the last it heard. */
	stalledLastAt: number;
	/** close() calls on a stalled socket, with when. */
	closes: { at: number; during: string }[];
	/** What the page is doing as a close happens: "", or the event being dispatched. */
	during: string;
	throwNext: number;
	throws: number;
	frozen: boolean;
	states: string[];
	stall(): void;
	thaw(): void;
}

async function wrap(page: Page) {
	await page.addInitScript(() => {
		const w = window as unknown as Wrapped;
		Object.assign(w, { sockets: [], sent: [], pingMs: 0, pings: 0, lastAt: 0, stalledLastAt: 0, closes: [], during: '', throwNext: 0, throws: 0, frozen: false, states: [] });
		const stalled = new WeakSet<WebSocket>();
		const Native = window.WebSocket;
		window.WebSocket = class extends Native {
			constructor(url: string | URL, protocols?: string | string[]) {
				if (w.throwNext > 0) {
					w.throwNext--;
					w.throws++;
					throw new DOMException('refused for the test', 'SecurityError');
				}
				super(url, protocols);
				const i = w.sockets.push(this) - 1;
				w.sent[i] = [];
				this.addEventListener('message', (e) => {
					if (stalled.has(this)) return;
					w.lastAt = Date.now();
					if (typeof e.data !== 'string') return;
					const m = JSON.parse(e.data) as { type?: string; ping_ms?: number };
					if (m.type === 'welcome' && typeof m.ping_ms === 'number') w.pingMs = m.ping_ms;
					if (m.type === 'ping') w.pings++;
				});
				// The feed's handler hears nothing once the socket is stalled.
				const own = Object.getOwnPropertyDescriptor(Native.prototype, 'onmessage')!;
				Object.defineProperty(this, 'onmessage', {
					configurable: true,
					get: () => own.get!.call(this),
					set: (fn: ((e: MessageEvent) => void) | null) =>
						own.set!.call(
							this,
							fn &&
								((e: MessageEvent) => {
									if (!stalled.has(this)) fn.call(this, e);
								})
						)
				});
			}
			send(data: string) {
				w.sent[w.sockets.indexOf(this)].push(JSON.parse(data));
				super.send(data);
			}
			close(code?: number, reason?: string) {
				if (stalled.has(this)) w.closes.push({ at: Date.now(), during: w.during });
				super.close(code, reason);
			}
		};
		w.stall = () => {
			stalled.add(w.sockets.at(-1)!);
			w.stalledLastAt = w.lastAt;
		};

		// Frozen, a timer that comes due waits for the thaw, as in a page
		// iOS has frozen in the background.
		const held = new Map<number, () => void>();
		const realSet = window.setTimeout.bind(window);
		const realClear = window.clearTimeout.bind(window);
		window.setTimeout = ((fn: TimerHandler, ms?: number, ...args: unknown[]) => {
			if (typeof fn !== 'function') return realSet(fn, ms, ...args);
			const id: number = realSet(() => {
				if (w.frozen) held.set(id, () => fn(...args));
				else fn(...args);
			}, ms);
			return id;
		}) as typeof window.setTimeout;
		window.clearTimeout = ((id?: number) => {
			if (id !== undefined) held.delete(id);
			realClear(id);
		}) as typeof window.clearTimeout;
		w.thaw = () => {
			w.frozen = false;
			const due = [...held.values()];
			held.clear();
			for (const f of due) realSet(f, 0);
		};
	});
}

/** Reads the wrapper's state. */
const read = <K extends keyof Wrapped>(page: Page, k: K) => page.evaluate((k) => (window as unknown as Wrapped)[k], k) as Promise<Wrapped[K]>;
const socketCount = (page: Page) => page.evaluate(() => (window as unknown as Wrapped).sockets.length);

/**
 * Listens through the wrapper, keeps the display's states from then on,
 * and returns how long a socket may be silent: 1.5 times the welcome's
 * ping_ms.
 */
async function listenWrapped(page: Page) {
	await wrap(page);
	await listen(page, 'webcodecs');
	await page.evaluate(() => {
		const ww = window as unknown as Wrapped;
		new MutationObserver(() => {
			const s = document.querySelector('section[aria-label="Now playing"]')?.getAttribute('data-state');
			if (s && ww.states.at(-1) !== s) ww.states.push(s);
		}).observe(document.body, { subtree: true, attributes: true, attributeFilter: ['data-state'] });
	});
	const pingMs = await read(page, 'pingMs');
	expect(pingMs, "the welcome's ping_ms").toBeGreaterThan(0);
	return pingMs * 1.5;
}

/** A new socket took the set, resuming from the last event ID, and the next call plays with no press. */
async function resumesAndPlays(page: Page, unit: number) {
	await expect
		.poll(() => page.evaluate(() => (window as unknown as Wrapped).sent.filter((s) => s.length > 0).length), { timeout: 15_000 })
		.toBeGreaterThanOrEqual(2);
	const sent = (await read(page, 'sent')).filter((s) => s.length > 0);
	expect(sent.at(-1)![0].last_event_id, 'the new socket resumes from the last event ID (R37)').toBeGreaterThan(0);
	await waiting(page);
	await sendCalls([{ unit, atMs: 200, pcm: [bursts] }]);
	await playedFrom(page, unit);
}

test('@live a socket that stays open but goes silent is dropped after 1.5 pings, and the feed resumes by itself (#241)', async ({ page }) => {
	const silence = await listenWrapped(page);
	await page.evaluate(() => (window as unknown as Wrapped).stall());
	await expect.poll(() => read(page, 'closes').then((c) => c.length), { timeout: silence + 10_000 }).toBe(1);
	const [close] = await read(page, 'closes');
	const lastAt = await read(page, 'stalledLastAt');
	// Dropped by the silence's timer, about 1.5 pings after the last thing heard.
	expect(close.during).toBe('');
	expect(close.at - lastAt).toBeGreaterThanOrEqual(silence - 200);
	expect(close.at - lastAt).toBeLessThan(silence + 3_000);
	// The dock said so meanwhile: Connecting, not live and silent.
	await expect.poll(() => read(page, 'states'), { timeout: 15_000 }).toContain('connecting');
	await resumesAndPlays(page, 5901);
});

test('@live back online, a silent socket is dropped at once, without waiting for a timer (#241)', async ({ page }) => {
	const silence = await listenWrapped(page);
	await page.evaluate(() => {
		const ww = window as unknown as Wrapped;
		ww.frozen = true;
		ww.stall();
	});
	await page.waitForTimeout(silence + 1_000);
	// Frozen, the timer hasn't run: nothing has noticed.
	expect(await read(page, 'closes')).toEqual([]);
	await page.evaluate(() => {
		const ww = window as unknown as Wrapped;
		ww.during = 'online';
		dispatchEvent(new Event('online'));
		ww.during = '';
	});
	expect((await read(page, 'closes')).map((c) => c.during)).toEqual(['online']);
	await page.evaluate(() => (window as unknown as Wrapped).thaw());
	await resumesAndPlays(page, 5902);
});

test('@live back in front, a silent socket is dropped at once, without waiting for a timer (#241)', async ({ page }) => {
	const silence = await listenWrapped(page);
	await page.evaluate(() => {
		const ww = window as unknown as Wrapped & { vis: string };
		ww.vis = 'visible';
		Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => ww.vis });
		Object.defineProperty(document, 'hidden', { configurable: true, get: () => ww.vis === 'hidden' });
		ww.frozen = true;
		ww.stall();
		ww.vis = 'hidden';
		document.dispatchEvent(new Event('visibilitychange'));
	});
	await page.waitForTimeout(silence + 1_000);
	// Hidden and frozen: nothing has noticed, and a hidden page's event
	// doesn't either.
	await page.evaluate(() => {
		const ww = window as unknown as Wrapped;
		ww.during = 'hidden';
		document.dispatchEvent(new Event('visibilitychange'));
		ww.during = '';
	});
	expect(await read(page, 'closes')).toEqual([]);
	await page.evaluate(() => {
		const ww = window as unknown as Wrapped & { vis: string };
		ww.vis = 'visible';
		ww.during = 'visible';
		document.dispatchEvent(new Event('visibilitychange'));
		ww.during = '';
	});
	expect((await read(page, 'closes')).map((c) => c.during)).toEqual(['visible']);
	await page.evaluate(() => (window as unknown as Wrapped).thaw());
	await resumesAndPlays(page, 5903);
});

test('@live a healthy feed with long quiet gaps is never dropped: the pings keep it (#241)', async ({ page }) => {
	const silence = await listenWrapped(page);
	// Three silences' worth with no calls, and the page coming back to the
	// front and online now and then, as a phone's would.
	for (let i = 0; i < 3; i++) {
		await page.waitForTimeout(silence);
		await page.evaluate(() => {
			dispatchEvent(new Event('online'));
			document.dispatchEvent(new Event('visibilitychange'));
		});
	}
	expect(await socketCount(page)).toBe(1);
	expect(await read(page, 'pings'), 'pings heard').toBeGreaterThanOrEqual(4);
	expect(await read(page, 'states'), "the display's states since listening").toEqual([]);
	await expect(display(page)).toHaveAttribute('data-state', 'waiting');
	await sendCalls([{ unit: 5904, atMs: 200, pcm: [bursts] }]);
	await playedFrom(page, 5904);
});

test('@live a new WebSocket that throws is a failed try: the feed keeps trying (#241)', async ({ page }) => {
	await listenWrapped(page);
	await page.evaluate(() => {
		const ww = window as unknown as Wrapped;
		ww.throwNext = 2;
		ww.sockets.at(-1)!.close();
	});
	await expect.poll(() => read(page, 'throws'), { timeout: 15_000 }).toBe(2);
	await expect.poll(() => socketCount(page), { timeout: 30_000 }).toBe(2);
	await resumesAndPlays(page, 5905);
});
