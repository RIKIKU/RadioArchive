// THROWAWAY (issue #240): the alongside-music test page's test sound
// (/lab/alongside). A call-like sound made with Web Audio, so it needs no
// recording and no live traffic: two short beeps, about 2.5 s of a
// voice-like buzz in syllables, and a lower beep at the end. About 3.5 s
// in all. Remove it with the page.

/**
 * Schedules the test sound at `at` (the context's time) into `out`. Returns
 * the node that ends last: its `ended` event is the sound's end.
 */
export function testSound(ctx: BaseAudioContext, out: AudioNode, at: number): AudioScheduledSourceNode {
	const level = ctx.createGain();
	level.gain.value = 0.5;
	level.connect(out);

	const beep = (t: number, freq: number, len: number) => {
		const o = ctx.createOscillator();
		const g = ctx.createGain();
		o.frequency.value = freq;
		g.gain.setValueAtTime(0, t);
		g.gain.linearRampToValueAtTime(0.6, t + 0.01);
		g.gain.setValueAtTime(0.6, t + len - 0.02);
		g.gain.linearRampToValueAtTime(0, t + len);
		o.connect(g).connect(level);
		o.start(t);
		o.stop(t + len);
		return o;
	};
	beep(at, 1000, 0.12);
	beep(at + 0.2, 1000, 0.12);

	// The "voice": a buzz through a band-pass, in syllables of 0.12-0.3 s.
	const v0 = at + 0.5;
	const buzz = ctx.createOscillator();
	buzz.type = 'sawtooth';
	buzz.frequency.setValueAtTime(140, v0);
	const band = ctx.createBiquadFilter();
	band.type = 'bandpass';
	band.frequency.value = 1100;
	band.Q.value = 0.8;
	const words = ctx.createGain();
	words.gain.setValueAtTime(0, v0);
	const syllables = [0.18, 0.12, 0.26, 0.15, 0.22, 0.3, 0.12, 0.2, 0.16, 0.24];
	let t = v0;
	for (const [i, len] of syllables.entries()) {
		buzz.frequency.setValueAtTime(120 + ((i * 37) % 60), t);
		words.gain.linearRampToValueAtTime(0.9, t + 0.03);
		words.gain.setValueAtTime(0.9, t + len - 0.04);
		words.gain.linearRampToValueAtTime(0, t + len);
		t += len + 0.06;
	}
	buzz.connect(band).connect(words).connect(level);
	buzz.start(v0);
	buzz.stop(t);

	return beep(t + 0.15, 700, 0.25);
}
