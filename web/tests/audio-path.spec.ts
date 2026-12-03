/// <reference types="node" />
// The two audio paths compared (SPEC.md R127; ADR 0071, issue #201): Web
// Audio straight to the speakers (direct), as the players have always
// played, and carried by an <audio> element through a MediaStream
// (routed), as they play on an iPhone or iPad. Each is measured in this
// browser from a press, as the players start:
//
// - start: from the press until audio can be heard: the context running,
//   and, routed, the element's play() resolved and the element playing;
// - loopback (routed only): how much later a tone burst comes out of the
//   element's captured stream than it went in, measured sample-accurately
//   in the context's own time (the element's captureStream, where the
//   browser has one);
// - sink: how long after its scheduled time the burst reaches the sound
//   server, where the browser plays to one and parec is installed (below);
//   the whole output latency of each path, the element's own sink included;
// - the context's own latencies (baseLatency, outputLatency), the same for
//   both paths;
// - refused: the element's play() refused; stalls: the element's waiting
//   or stalled events during 3 s of tone.
//
// It prints one line per path, the median of 5 runs, for the PR (ADR 0071
// keeps the numbers). It asserts only what must hold everywhere: the
// direct path starts. Whether the routed path is used is the browser's
// (output.ts): this measures why.
import { test, expect, type Page } from '@playwright/test';
import { spawn, spawnSync } from 'node:child_process';

// Where the browser plays to a sound server (Firefox does, and others may)
// and PulseAudio's parec is installed, the sound itself is timed too: from
// the press to the first loud samples reaching the server's sink (sink).
// CI's image has no parec, so CI prints n/a.
const parec = spawnSync('parec', ['--version']).status === 0;

/** Listens to the sound server's default sink; resolves with the wall-clock time loud audio first arrives, or null. */
function listenToSink(ms: number): { ready: Promise<void>; heard: Promise<number | null> } {
	const p = spawn('parec', ['--raw', '--format=s16le', '--rate=48000', '--channels=1', '--latency-msec=5', '-d', '@DEFAULT_MONITOR@']);
	let at: number | null = null;
	const ready = new Promise<void>((res) => setTimeout(res, 400));
	const heard = new Promise<number | null>((res) => {
		const done = () => {
			p.kill();
			res(at);
		};
		const timer = setTimeout(done, ms);
		p.stdout.on('data', (b: Buffer) => {
			if (at !== null) return;
			for (let i = 0; i + 1 < b.length; i += 2)
				if (Math.abs(b.readInt16LE(i)) > 3000) {
					at = Date.now();
					clearTimeout(timer);
					done();
					return;
				}
		});
		p.on('error', () => done());
	});
	return { ready, heard };
}

interface Run {
	sink: number | null;
	start: number;
	loopback: number | null;
	base: number | null;
	output: number | null;
	refused: boolean;
	/** Waits that never settled: resume() or the element's play(). */
	hung: string[];
	stalls: number;
}

async function measure(page: Page, path: 'direct' | 'routed'): Promise<Run> {
	await page.evaluate((path) => {
		const w = window as unknown as { run?: Promise<object> };
		document.getElementById('measure')?.remove();
		const b = document.createElement('button');
		b.id = 'measure';
		b.textContent = 'Measure';
		b.style.position = 'fixed';
		b.style.top = '0';
		b.style.left = '0';
		b.style.zIndex = '1000';
		document.body.append(b);
		b.addEventListener('click', () => {
			w.run = (async () => {
				const t0 = performance.now();
				const ctx = new AudioContext({ latencyHint: 'interactive' });
				let el: HTMLAudioElement | undefined;
				let dest: MediaStreamAudioDestinationNode | undefined;
				let played: Promise<unknown> = Promise.resolve();
				let refused = false;
				let stalls = 0;
				if (path === 'routed') {
					dest = ctx.createMediaStreamDestination();
					el = document.createElement('audio');
					el.srcObject = dest.stream;
					document.body.append(el);
					el.addEventListener('waiting', () => stalls++);
					el.addEventListener('stalled', () => stalls++);
					played = el.play().catch(() => (refused = true));
				}
				const out: AudioNode = dest ?? ctx.destination;
				// Each wait is bounded: one that never settles is reported, not waited on.
				const hung: string[] = [];
				const within = (p: Promise<unknown>, what: string) =>
					Promise.race([p.then(() => true), new Promise<boolean>((res) => setTimeout(() => res(false), 4000))]).then((ok) => {
						if (!ok) hung.push(what);
					});
				await within(ctx.resume(), 'resume()');
				await within(played, 'play()');
				if (el && !refused && el.readyState < 3)
					await new Promise((res) => {
						el!.addEventListener('playing', res, { once: true });
						setTimeout(res, 3000);
					});
				const start = performance.now() - t0;

				// A 1 kHz burst, 0.3 s from now, into the output; watched as it
				// goes in (A) and, routed, as it comes out of the element (B).
				const sink = ctx.createGain();
				sink.gain.value = 0;
				sink.connect(ctx.destination);
				const watch = (src: AudioNode) => {
					const sp = ctx.createScriptProcessor(1024, 1, 1);
					let at: number | null = null;
					sp.onaudioprocess = (e) => {
						if (at !== null) return;
						const d = e.inputBuffer.getChannelData(0);
						for (let i = 0; i < d.length; i++)
							if (Math.abs(d[i]) > 0.1) {
								at = e.playbackTime + i / ctx.sampleRate;
								return;
							}
					};
					src.connect(sp);
					sp.connect(sink);
					return () => at;
				};
				const osc = ctx.createOscillator();
				osc.frequency.value = 1000;
				const env = ctx.createGain();
				env.gain.value = 0;
				osc.connect(env);
				env.connect(out);
				const inAt = watch(env);
				let outAt: (() => number | null) | undefined;
				const cap = el && ((el as unknown as { captureStream?: () => MediaStream }).captureStream?.() ?? (el as unknown as { mozCaptureStream?: () => MediaStream }).mozCaptureStream?.());
				if (cap && cap.getAudioTracks().length) outAt = watch(ctx.createMediaStreamSource(cap));
				const T = ctx.currentTime + 0.3;
				const burstWall = Date.now() + 300;
				env.gain.setValueAtTime(0.8, T);
				env.gain.setValueAtTime(0, T + 3);
				osc.start();
				await new Promise((res) => setTimeout(res, 3600));
				const a = inAt();
				const o = outAt?.() ?? null;
				const r = {
					start,
					burstWall,
					loopback: a !== null && o !== null ? (o - a) * 1000 : null,
					base: typeof ctx.baseLatency === 'number' ? ctx.baseLatency * 1000 : null,
					output: typeof ctx.outputLatency === 'number' ? ctx.outputLatency * 1000 : null,
					refused,
					hung,
					stalls
				};
				osc.stop();
				el?.pause();
				el?.remove();
				await within(ctx.close(), 'close()');
				return r;
			})();
		});
	}, path);
	const sink = parec ? listenToSink(8000) : undefined;
	await sink?.ready;
	await page.locator('#measure').click();
	const run = (await page.evaluate(() => (window as unknown as { run: Promise<Run & { burstWall: number }> }).run)) as Run & { burstWall: number };
	const heardAt = sink ? await sink.heard : null;
	return { ...run, sink: heardAt === null ? null : heardAt - run.burstWall };
}

const median = (xs: number[]) => {
	const s = xs.slice().sort((a, b) => a - b);
	return s.length ? s[Math.floor(s.length / 2)] : NaN;
};
const ms = (x: number | null | undefined) => (x === null || x === undefined || Number.isNaN(x) ? 'n/a' : `${x.toFixed(1)} ms`);

test('the direct and routed paths: time to start, loopback through the element, refusals and stalls', async ({ page }, info) => {
	test.setTimeout(3 * 60_000);
	await page.goto('/recent');
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	for (const path of ['direct', 'routed'] as const) {
		const runs: Run[] = [];
		for (let i = 0; i < 5; i++) runs.push(await measure(page, path));
		const loop = runs.map((r) => r.loopback).filter((x): x is number => x !== null);
		const sink = runs.map((r) => r.sink).filter((x): x is number => x !== null);
		console.log(
			`AUDIO-PATH [${info.project.name}] ${path}: start ${ms(median(runs.map((r) => r.start)))} (runs ${runs.map((r) => r.start.toFixed(0)).join('/')}), ` +
				`sink ${sink.length ? `${ms(median(sink))} (runs ${sink.map((x) => x.toFixed(0)).join('/')})` : 'n/a'}, ` +
				`loopback ${loop.length ? ms(median(loop)) : 'n/a'}, baseLatency ${ms(runs[0].base)}, outputLatency ${ms(runs[0].output)}, ` +
				`refused ${runs.filter((r) => r.refused).length}/5, stalls ${runs.reduce((n, r) => n + r.stalls, 0)}, ` +
				`never settled: ${runs.flatMap((r) => r.hung).join(', ') || 'none'}`
		);
		if (path === 'direct') expect(runs.every((r) => r.start < 5000)).toBe(true);
	}
});
