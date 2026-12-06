// THROWAWAY (issue #201): what the iPhone test page (/lab/iphone) watches
// of the site's own audio, without changing the player.
//
// While installed, every AudioContext the page makes (the dock's player,
// player.svelte.ts, and a replay, replay.svelte.ts) is one of Probed's: it
// logs its state changes (iOS's "interrupted" among them) and refused
// resumes. With routing on, a context made from then on plays through an
// <audio> element instead of straight to the speakers: its destination is a
// MediaStream, which the element plays. That tells whether iOS treats the
// site's Web Audio as media playback (background, lock screen) once an
// element carries it. The alongside-music test page (/lab/alongside, #240)
// uses it too, routing nothing. Remove it with the last of those pages.

export type Log = (kind: string, text: string) => void;

export interface Probe {
	/** Contexts made from now on play through the element. */
	route: boolean;
	/** The last context made while installed. */
	readonly last: AudioContext | undefined;
	uninstall(): void;
}

/** Wraps window.AudioContext until uninstall. el is the element routed audio plays through. */
export function installProbe(log: Log, el: HTMLAudioElement): Probe {
	const Original = window.AudioContext;
	let n = 0;
	const probe: { route: boolean; last: AudioContext | undefined; uninstall(): void } = {
		route: false,
		last: undefined,
		uninstall() {
			window.AudioContext = Original;
		}
	};
	if (typeof Original !== 'function') {
		log('env', 'no AudioContext in this browser');
		return probe;
	}

	class Probed extends Original {
		#name: string;
		#routed: boolean;
		#stream: MediaStreamAudioDestinationNode | undefined;

		constructor(opts?: AudioContextOptions) {
			super(opts);
			this.#name = `ctx#${++n}`;
			this.#routed = probe.route;
			probe.last = this;
			log('audioctx', `${this.#name} made (${this.#routed ? 'through the audio element' : 'straight to the speakers'}), state ${this.state}, ${this.sampleRate} Hz`);
			this.addEventListener('statechange', () => log('audioctx', `${this.#name} state ${this.state}`));
		}

		// Routed, the graph ends in a MediaStream the element plays. It's
		// asked for first inside the press that made the context, so the
		// element's play() is still in the gesture. (Installed as a getter
		// below: the DOM's types declare destination a property.)
		routedDestination(speakers: AudioDestinationNode): AudioNode {
			if (!this.#routed) return speakers;
			if (!this.#stream) {
				try {
					this.#stream = this.createMediaStreamDestination();
					el.srcObject = this.#stream.stream;
					void playEl(el, log, `${this.#name} element`);
				} catch (e) {
					log('error', `${this.#name}: couldn't route through the element (${String(e)}); straight to the speakers`);
					this.#routed = false;
					return speakers;
				}
			}
			return this.#stream;
		}

		override resume(): Promise<void> {
			if (this.#routed && el.paused && el.srcObject) playEl(el, log, `${this.#name} element (on resume)`);
			return super.resume().catch((e) => {
				log('rejected', `${this.#name} resume() refused: ${String(e)}`);
				throw e;
			});
		}

		override close(): Promise<void> {
			if (this.#stream && el.srcObject === this.#stream.stream) {
				el.pause();
				el.srcObject = null;
			}
			return super.close();
		}
	}

	const speakers = Object.getOwnPropertyDescriptor(BaseAudioContext.prototype, 'destination')?.get;
	if (speakers)
		Object.defineProperty(Probed.prototype, 'destination', {
			configurable: true,
			get(this: Probed) {
				return this.routedDestination(speakers.call(this) as AudioDestinationNode);
			}
		});
	else log('env', "can't route through an element here: no destination getter");

	window.AudioContext = Probed as typeof AudioContext;
	return probe;
}

/** el.play(), logging a refusal. */
export function playEl(el: HTMLAudioElement, log: Log, what: string): Promise<boolean> {
	try {
		return el.play().then(
			() => true,
			(e) => {
				log('rejected', `${what} play() refused: ${e?.name ?? ''} ${e?.message ?? String(e)}`.trim());
				return false;
			}
		);
	} catch (e) {
		log('rejected', `${what} play() threw: ${String(e)}`);
		return Promise.resolve(false);
	}
}

/** Logs what an element does that matters here: errors, stalls, pauses the page didn't ask for. */
export function watchElement(el: HTMLAudioElement, name: string, log: Log, pausedByUs: () => boolean): () => void {
	const on: [string, () => void][] = [
		['error', () => log('error', `${name} error ${el.error?.code ?? '?'} ${el.error?.message ?? ''}`.trim())],
		['stalled', () => log('stall', `${name} stalled`)],
		['waiting', () => log('stall', `${name} waiting (buffering)`)],
		['pause', () => !pausedByUs() && !el.ended && log('paused', `${name} paused, not by the page`)],
		['play', () => log('element', `${name} play`)]
	];
	for (const [k, f] of on) el.addEventListener(k, f);
	return () => {
		for (const [k, f] of on) el.removeEventListener(k, f);
	};
}
