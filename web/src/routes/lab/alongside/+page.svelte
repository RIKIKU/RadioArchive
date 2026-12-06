<script lang="ts">
	// THROWAWAY (issue #240): the alongside-music test page, /lab/alongside.
	// Not in the menu and not a page of the app (R84): the iPhone tester opens
	// it with a music app playing, to find out whether the home-screen app can
	// play calls alongside the music, lowering it for each call the way
	// navigation prompts do, and still play with the phone locked. The
	// results decide whether an "alongside" choice ships on iPhone. Remove
	// it, with src/lib/lab/alongside*.ts, once they're in.
	//
	// It tries three ways, one at a time (alongside.ts): ADR 0071's path as
	// it is; Safari's navigator.audioSession.type "transient" before each
	// sound and "auto" after; "ambient" for the whole run. What plays is a
	// call-like test sound every 20 s through the app's own output
	// (output.ts: carried by an <audio> element on an iPhone), or live calls
	// through the dock's own player, as /lab/iphone does. It logs, with
	// times, kept in this browser so it lasts a reload: each sound's start
	// and end, the element's play() and pauses, the audio session's type and
	// state, visibility, Media Session presses. Copy results hands it over
	// as text, with the tester's notes.
	//
	// It reads only the public API (catalogue, the live feed): nothing of
	// the admin's.
	import { onDestroy, onMount, tick, untrack } from 'svelte';
	import { usePlayer } from '#lib/audio/context.ts';
	import { Output, outputPath } from '#lib/audio/output.ts';
	import { APP_ICON } from '#lib/audio/media-session.svelte.ts';
	import { listeningState } from '#lib/listening/state.svelte.ts';
	import { indexOf, resolve, type Catalogue, type Index } from '#lib/listening/set.ts';
	import { sendListeningSet, type LiveTalkgroup } from '#lib/live/listening-set.ts';
	import { appended, lineOf, logText, readLog, standaloneText, writeLog, type LogEntry, type Store } from '#lib/lab/iphone-log.ts';
	import { installProbe, playEl, watchElement, type Probe } from '#lib/lab/iphone-audio.ts';
	import { ALONGSIDE_LOG_KEY, ALONGSIDE_NOTES_KEY, MODES, everyMs, modeName, sessionPlan, sessionText, type Mode } from '#lib/lab/alongside.ts';
	import { testSound } from '#lib/lab/alongside-audio.ts';

	const player = usePlayer();
	const listening = listeningState();

	// ---- The log -------------------------------------------------------
	const store: Store | undefined = (() => {
		try {
			return localStorage;
		} catch {
			return undefined;
		}
	})();
	let entries: LogEntry[] = $state(readLog(store, ALONGSIDE_LOG_KEY));
	let unsaved = $state(false);
	// Untracked: the effects below log, and mustn't depend on the log itself.
	function log(kind: string, text: string) {
		untrack(() => {
			entries = appended(entries, { at: Date.now(), kind, text });
			unsaved = !writeLog(store, entries, ALONGSIDE_LOG_KEY);
		});
	}
	const shown = $derived(entries.slice(-300).reverse());

	let notes = $state(
		(() => {
			try {
				return store?.getItem(ALONGSIDE_NOTES_KEY) ?? '';
			} catch {
				return '';
			}
		})()
	);
	function keepNotes() {
		try {
			store?.setItem(ALONGSIDE_NOTES_KEY, notes);
		} catch {
			// Not kept: copy them before a reload.
		}
	}

	// ---- Where it runs -------------------------------------------------
	interface AudioSession extends EventTarget {
		type: string;
		state?: string;
	}
	const nav = navigator as Navigator & { standalone?: boolean; audioSession?: AudioSession };
	const audioSession = nav.audioSession;
	const displayStandalone = matchMedia('(display-mode: standalone)').matches;
	const standalone = !!nav.standalone || displayStandalone;
	const where = standaloneText(nav.standalone, displayStandalone);
	const path = outputPath();
	const every = everyMs(location.search);
	const heading = () => [
		'RadioArchive alongside-music test (issue #240)',
		`copied ${new Date().toString()}`,
		`running: ${where}`,
		`user agent: ${navigator.userAgent}`,
		`audio session: ${sessionText(audioSession)}`,
		`audio path: ${path === 'routed' ? 'carried by an audio element' : 'straight to the speakers'}`,
		`test sound every ${every / 1000} s`,
		'',
		'Notes:',
		notes.trim() || '(none)'
	];

	// The session as it reads now, for the page.
	let sessionNow = $state(sessionText(audioSession));
	const readSession = () => (sessionNow = sessionText(audioSession));

	/** Sets navigator.audioSession.type, logging it. */
	function setType(type: string, why: string) {
		if (!audioSession) return;
		try {
			const before = audioSession.type;
			audioSession.type = type;
			log('session', `type ${before} -> ${audioSession.type} (${why}; ${document.visibilityState})`);
		} catch (e) {
			log('error', `audioSession.type = ${type}: ${String(e)}`);
		}
		readSession();
	}

	// ---- Choices -------------------------------------------------------
	type Source = 'tone' | 'live';
	let mode: Mode = $state('baseline');
	let source: Source = $state('tone');
	let stopBetween = $state(false);
	let liveScope: 'set' | 'all' = $state(listening.saved.length ? 'set' : 'all');

	// ---- What's playing ------------------------------------------------
	let ix: Index | undefined = $state();
	let loadFailed = $state('');
	let running: Source | undefined = $state();
	let runMode: Mode = 'baseline';
	let paused = $state(false);
	let status = $state('');
	let played = $state(0);
	let ended = $state(0);
	let ctx: AudioContext | undefined;
	let output: Output | undefined;
	let timer: ReturnType<typeof setTimeout> | undefined;
	let elPausedByUs = false;
	let probe: Probe | undefined;
	/** Not played: installProbe wants an element, and nothing here is routed by it. */
	let probeEl: HTMLAudioElement;

	async function loadCatalogue() {
		try {
			const r = await fetch('/api/v1/catalogue', { headers: { Accept: 'application/json' } });
			if (!r.ok) throw new Error(`HTTP ${r.status}`);
			ix = indexOf((await r.json()) as Catalogue);
		} catch (e) {
			loadFailed = `Couldn't load the talkgroups for live calls (${String(e)}).`;
			log('error', `catalogue: ${String(e)}`);
		}
	}

	// ---- The Media Session (lock screen, Control Centre) ---------------
	const session = 'mediaSession' in navigator ? navigator.mediaSession : undefined;
	const abs = (u: string) => new URL(u, location.href).href;

	/** The test sound's title on the lock screen (live calls keep the app's own). */
	function setMeta(title: string | undefined) {
		if (!session) return;
		try {
			session.metadata = title ? new MediaMetadata({ title, artist: 'RadioArchive', album: 'Alongside test', artwork: [{ src: abs(APP_ICON), sizes: '512x512', type: 'image/png' }] }) : null;
		} catch (e) {
			log('error', `mediaSession metadata: ${String(e)}`);
		}
	}
	function sessionState(s: MediaSessionPlaybackState) {
		try {
			if (session) session.playbackState = s;
		} catch {
			// Not settable here.
		}
	}

	const ACTIONS: MediaSessionAction[] = ['play', 'pause', 'stop', 'nexttrack', 'previoustrack'];
	// Each press is logged, then does what the app's own lock screen does
	// (media-session.svelte.ts); for the test sound, next plays one now.
	function installSession() {
		if (!session) return log('env', 'no Media Session in this browser');
		const handlers: [MediaSessionAction, () => void][] = [
			['play', () => resume()],
			['pause', () => pause()],
			['stop', () => stop()],
			['nexttrack', () => (running === 'live' ? player.skip() : running === 'tone' && !paused ? soundNow() : undefined)],
			['previoustrack', () => undefined]
		];
		for (const [action, f] of handlers) {
			try {
				session.setActionHandler(action, () => {
					log('media-key', `${action} pressed (${document.visibilityState})`);
					f();
				});
			} catch (e) {
				log('env', `mediaSession ${action}: not supported (${String(e)})`);
			}
		}
	}

	/** The dock's own listening or replay stops first, so only this test plays. */
	function quietDock() {
		if (player.phase !== 'stopped') {
			log('stop', "the dock's player was listening: stopped it");
			player.stop();
		}
		player.replay.stop();
	}

	// ---- The test sound ------------------------------------------------
	const elState = () => (output?.el ? (output.el.paused ? 'element paused' : 'element playing') : 'no element');

	/** The output's element plays, its play() logged. */
	function playElement(what: string) {
		const el = output?.el;
		if (!el) return;
		elPausedByUs = false;
		output!.play();
		void playEl(el, log, what).then((ok) => ok && log('element', `${what}: play() resolved (${document.visibilityState})`));
	}

	/** Start: call it from the press, so audio may start. */
	function startTone() {
		stop();
		quietDock();
		runMode = mode;
		const plan = sessionPlan(runMode);
		// Before any audio: "ambient" is for the whole run.
		if (plan.start) setType(plan.start, 'start');
		try {
			ctx = new AudioContext();
		} catch (e) {
			log('error', `AudioContext: ${String(e)}`);
			return;
		}
		output = new Output(ctx, 'live');
		running = 'tone';
		paused = false;
		played = 0;
		ended = 0;
		log('start', `way ${modeName[runMode]}; test sound every ${every / 1000} s${stopBetween ? ', audio stopped between sounds' : ''}; ${output.path === 'routed' ? 'carried by an audio element' : 'straight to the speakers'}; ${where}`);
		if (output.el) {
			watched.add(output.el);
			offs.push(watchElement(output.el, 'test element', log, () => elPausedByUs || !running));
			playElement('test element (start)');
		}
		void ctx.resume().catch(() => undefined);
		installSession();
		sessionState('playing');
		soundNow();
		// The dock's own lock-screen display may clear it as the dock stops.
		void tick().then(() => running === 'tone' && setMeta(`Test sound ${played}`));
	}

	/** One test sound now, and the next one planned. */
	function soundNow() {
		clearTimeout(timer);
		timer = undefined;
		if (!ctx || !output || running !== 'tone' || paused) return;
		const plan = sessionPlan(runMode);
		if (plan.beforeSound) setType(plan.beforeSound, `before sound ${played + 1}`);
		if (stopBetween && output.el?.paused) playElement(`test element (sound ${played + 1})`);
		const n = ++played;
		const c = ctx;
		const last = testSound(c, output.node, c.currentTime + 0.05);
		log('sound-start', `test sound ${n} (${document.visibilityState}; context ${c.state}; ${elState()})`);
		status = `Test sound ${n} playing…`;
		setMeta(`Test sound ${n}`);
		last.onended = () => {
			if (ctx !== c) return;
			ended++;
			log('sound-end', `test sound ${n} ended (${document.visibilityState}; context ${c.state})`);
			// A newer sound already playing (sounds closer than their length) keeps its session.
			if (running !== 'tone' || paused || n !== played) return;
			if (plan.afterSound) setType(plan.afterSound, `after sound ${n}`);
			if (stopBetween && output?.el) {
				elPausedByUs = true;
				output.pause();
			}
			status = `Played ${n}. The next in about ${Math.max(0, Math.round((planned - Date.now()) / 1000))} s.`;
		};
		const planned = Date.now() + every;
		timer = setTimeout(() => {
			timer = undefined;
			const late = Date.now() - planned;
			if (late > 2000) log('frozen', `the next sound's timer fired ${Math.round(late / 1000)} s late (${document.visibilityState})`);
			soundNow();
		}, every);
	}

	// ---- Live: the dock's own player -----------------------------------
	function liveSet(): LiveTalkgroup[] {
		if (!ix) return [];
		const ts = liveScope === 'set' ? resolve(ix, listening.saved).map((r) => r.talkgroup) : ix.catalogue.talkgroups;
		return ts.map((t) => ({ system: t.system, id: t.id }));
	}

	/** Start live: call it from the press. */
	function startLive() {
		if (!ix) return;
		stop();
		quietDock();
		const set = liveSet();
		if (!set.length) {
			log('error', 'live: the listening set is empty here; choose "every public talkgroup"');
			return;
		}
		runMode = mode;
		const plan = sessionPlan(runMode);
		if (plan.start) setType(plan.start, 'start');
		running = 'live';
		paused = false;
		played = 0;
		ended = 0;
		inCall = false;
		liveCall = '';
		log('start', `way ${modeName[runMode]}; live calls through the dock's player; ${set.length} talkgroups (${liveScope === 'set' ? 'your listening set' : 'every public talkgroup'}); ${where}`);
		sendListeningSet(set);
		void player.start();
		installSession();
		status = 'Listening live: calls play as they come.';
	}

	// Each live call: "transient" as it starts, "auto" once none is playing.
	let liveCall = '';
	let inCall = false;
	$effect(() => {
		const p = player.playing;
		if (running !== 'live') return;
		const id = p?.callId ?? '';
		if (id === liveCall) return;
		liveCall = id;
		const plan = sessionPlan(runMode);
		if (p) {
			played++;
			const name = `${p.talkgroup.name} (TG ${p.talkgroup.label || p.talkgroup.id})`;
			status = `Live: ${name}`;
			log('call', `call ${played}: ${name} (${document.visibilityState})`);
			if (!inCall && plan.beforeSound) setType(plan.beforeSound, `before call ${played}`);
			inCall = true;
		} else {
			status = 'Listening live: waiting for a call.';
			if (inCall && plan.afterSound) setType(plan.afterSound, 'no call playing');
			inCall = false;
		}
	});
	$effect(() => {
		const c = player.connected;
		if (running === 'live') log('live', c ? 'feed connected' : 'feed not connected');
	});
	$effect(() => {
		if (player.failure) log('error', `live: ${player.failure}`);
	});

	// ---- The controls --------------------------------------------------
	function pause() {
		if (!running || paused) return;
		paused = true;
		clearTimeout(timer);
		timer = undefined;
		if (running === 'live') player.pauseAll();
		else {
			elPausedByUs = true;
			output?.pause();
			void ctx?.suspend();
		}
		sessionState('paused');
		status = 'Paused.';
	}

	function resume() {
		if (!running || !paused) return;
		paused = false;
		sessionState('playing');
		if (running === 'live') {
			void player.resume();
			status = 'Listening live.';
			return;
		}
		if (!stopBetween) playElement('test element (resume)');
		void ctx?.resume().catch(() => undefined);
		soundNow();
	}

	function stop() {
		const was = running;
		const plan = sessionPlan(runMode);
		running = undefined;
		paused = false;
		clearTimeout(timer);
		timer = undefined;
		if (output) {
			elPausedByUs = true;
			output.close();
			output = undefined;
		}
		if (ctx) {
			void ctx.close().catch(() => undefined);
			ctx = undefined;
		}
		if (was === 'live') {
			player.stop();
			// The live feed hears the listening set again, not the test's.
			if (ix) sendListeningSet(resolve(ix, listening.saved).map((r) => ({ system: r.talkgroup.system, id: r.talkgroup.id })));
		}
		if (was) {
			log('stop', `stopped (${was}): ${played} ${was === 'tone' ? `sounds started, ${ended} ended` : 'calls'}`);
			if (plan.stop) setType(plan.stop, 'stop');
		}
		setMeta(undefined);
		sessionState('none');
		status = '';
	}

	// ---- Copying the results -------------------------------------------
	let copied = $state('');
	let textBox: HTMLTextAreaElement | undefined = $state();
	const resultText = () => logText(entries, heading());
	const done = 'Copied. Paste it into the GitHub issue, or a message to the owner.';
	async function copy() {
		const text = resultText();
		try {
			await navigator.clipboard.writeText(text);
			copied = done;
			return;
		} catch {
			// Fall back to selecting it.
		}
		if (textBox) {
			textBox.value = text;
			textBox.select();
			try {
				copied = document.execCommand('copy') ? done : "Couldn't copy: the text is selected below; copy it by hand.";
			} catch {
				copied = "Couldn't copy: the text is selected below; copy it by hand.";
			}
		}
	}
	const canShare = typeof navigator.share === 'function';
	async function share() {
		try {
			await navigator.share({ title: 'RadioArchive alongside-music test results', text: resultText() });
		} catch (e) {
			if ((e as Error)?.name !== 'AbortError') copied = `Couldn't share (${String(e)}). Use Copy results.`;
		}
	}
	function clearLog() {
		if (!confirm('Clear the log and notes? Copy them first if they hold results.')) return;
		entries = [];
		notes = '';
		keepNotes();
		unsaved = !writeLog(store, entries, ALONGSIDE_LOG_KEY);
		log('env', `log cleared; ${where}`);
	}

	// ---- What the page and the audio do --------------------------------
	const offs: (() => void)[] = [];
	function on(target: EventTarget, name: string, f: (e: Event) => void) {
		target.addEventListener(name, f);
		offs.push(() => target.removeEventListener(name, f));
	}
	type Announced = CustomEvent<{ call_id?: string; path?: string; source?: string; frames?: number; peak?: number; how?: string; player?: string; wanted?: string; reason?: string }>;
	const short = (id: string) => id.slice(0, 8);
	const watched = new WeakSet<HTMLAudioElement>();

	onMount(() => {
		log('env', `page opened: ${location.pathname}; ${where}`);
		log('env', `user agent: ${navigator.userAgent}`);
		log('env', `audio session: ${sessionText(audioSession)}${audioSession ? '' : ' (ways 2 and 3 change nothing here)'}`);
		log('env', `audio path: ${path}; Media Session ${session ? 'yes' : 'no'}`);
		probe = installProbe(log, probeEl);

		on(document, 'visibilitychange', () => {
			log('visibility', `${document.visibilityState}${running ? ` (while ${running}${paused ? ', paused' : ''}); audio session ${sessionText(audioSession)}` : ''}`);
			readSession();
		});
		on(window, 'pagehide', (e) => log('pagehide', `persisted=${(e as PageTransitionEvent).persisted}`));
		on(window, 'pageshow', (e) => log('pageshow', `persisted=${(e as PageTransitionEvent).persisted}`));
		on(document, 'freeze', () => log('lifecycle', 'freeze'));
		on(document, 'resume', () => log('lifecycle', 'resume'));
		if (audioSession && typeof audioSession.addEventListener === 'function')
			on(audioSession, 'statechange', () => {
				log('session', `state ${audioSession.state ?? '?'} (type ${audioSession.type}; ${document.visibilityState})`);
				readSession();
			});

		// The app's output (output.ts): made, or fallen back to the speakers.
		on(window, 'radioarchive:output', (e) => {
			const d = (e as Announced).detail;
			// The test sound's output says "live": it's made the way live listening's is.
			log('output', `${running === 'live' || d.player !== 'live' ? d.player : 'test sound'}: ${d.path}${d.reason ? ` (fell back: ${d.reason})` : ''}`);
			// Announced while it's made: the test sound's own is watched once startTone has it.
			queueMicrotask(() => {
				for (const el of document.querySelectorAll<HTMLAudioElement>('audio[data-radioarchive-output]')) {
					if (watched.has(el)) continue;
					watched.add(el);
					offs.push(watchElement(el, `${el.dataset.radioarchiveOutput} element`, log, () => !running || paused));
				}
			});
		});
		on(window, 'radioarchive:first-frame', (e) => {
			const d = (e as Announced).detail;
			log('call-start', `${short(d.call_id ?? '')} first audio (${d.source}; ${document.visibilityState})`);
		});
		on(window, 'radioarchive:played', (e) => {
			const d = (e as Announced).detail;
			if (running === 'live') ended++;
			log('call-end', `${short(d.call_id ?? '')} played out (${d.frames} frames, peak ${(d.peak ?? 0).toFixed(3)}; ${document.visibilityState})`);
		});
		on(window, 'radioarchive:ended', (e) => {
			const d = (e as Announced).detail;
			log('call-end', `${short(d.call_id ?? '')} stopped: ${d.how}`);
		});

		// Whether the page's timers stop: iOS freezes a page it has
		// suspended, and the gap shows here. The session's type is read
		// again too: iOS may change it.
		let lastTick = Date.now();
		const ticker = setInterval(() => {
			const now = Date.now();
			if (now - lastTick > 15_000) log('frozen', `the page's timers were held up about ${Math.round((now - lastTick) / 1000)} s (${document.visibilityState})`);
			lastTick = now;
			const before = sessionNow;
			readSession();
			if (running && sessionNow !== before) log('session', `now ${sessionNow} (not set by the page)`);
		}, 1000);
		offs.push(() => clearInterval(ticker));

		void loadCatalogue();
	});

	onDestroy(() => {
		stop();
		for (const off of offs) off();
		probe?.uninstall();
		if (session)
			for (const a of ACTIONS) {
				try {
					session.setActionHandler(a, null);
				} catch {
					// Not supported.
				}
			}
	});
</script>

<svelte:head>
	<title>Alongside music test · RadioArchive</title>
</svelte:head>

<div class="lab">
	<h1>Alongside music test</h1>
	<p class="where" class:standalone>{standalone ? 'Running from the home screen' : 'Running in the browser'}</p>
	<p class="lead">A throwaway test page (issue #240): can RadioArchive play calls while your music keeps going? Thank you for trying it.</p>

	<section aria-labelledby="steps-heading">
		<h2 id="steps-heading">What to try</h2>
		<p>Best from the home-screen app. It takes about 10 minutes for each way. Before you start:</p>
		<ul class="steps">
			<li>Start some music in a music app, and turn the volume up.</li>
			<li>Come back here. Note whether the side switch is on Silent.</li>
		</ul>
		<p>Then for each way, <strong>1</strong>, <strong>2</strong> and <strong>3</strong>, one at a time:</p>
		<ol class="steps">
			<li>Choose the way and press <strong>Start</strong>. A short beep-and-buzz sound plays now, then every {every / 1000} seconds.</li>
			<li>When it plays, what does the music do? It gets <strong>quieter</strong> for a moment, <strong>keeps going</strong> underneath at the same volume, or <strong>stops</strong>? Does it come back after?</li>
			<li>Lock the phone for 5 minutes. Count the test sounds you hear (about {Math.round(300_000 / every)} if all play). Does the music keep going?</li>
			<li>Wake the screen, but don't unlock it. What does the lock screen show: the music, or RadioArchive? Try its play and pause.</li>
			<li>Turn the Silent switch on for a minute. Do the test sounds still play? Does the music? Then turn it back.</li>
			<li>Unlock, press <strong>Stop</strong>, and write what you found in the notes box below.</li>
		</ol>
		<p>When all three are done, press <strong>Copy results</strong> and paste it into the issue, or send it to the owner.</p>
	</section>

	<section aria-labelledby="play-heading">
		<h2 id="play-heading">Play</h2>
		<p class="session" role="status">Audio session: {audioSession ? sessionNow : "not in this browser, so ways 2 and 3 can't change anything"}</p>

		<fieldset>
			<legend>Way</legend>
			{#each MODES as m}
				<label class="choice"><input type="radio" bind:group={mode} value={m} disabled={!!running} /> {modeName[m]}</label>
			{/each}
		</fieldset>

		<details>
			<summary>More choices (only if asked)</summary>
			<fieldset>
				<legend>What to play</legend>
				<label class="choice"><input type="radio" bind:group={source} value="tone" disabled={!!running} /> A test sound every {every / 1000} s</label>
				<label class="choice"><input type="radio" bind:group={source} value="live" disabled={!!running} /> Live calls, as the Listen page plays them</label>
			</fieldset>
			{#if source === 'tone'}
				<label class="choice"><input type="checkbox" bind:checked={stopBetween} disabled={!!running} /> Stop the audio between test sounds</label>
			{:else}
				<fieldset>
					<legend>Talkgroups</legend>
					<label class="choice"><input type="radio" bind:group={liveScope} value="set" disabled={!!running} /> Your listening set ({listening.saved.length})</label>
					<label class="choice"><input type="radio" bind:group={liveScope} value="all" disabled={!!running} /> Every public talkgroup</label>
				</fieldset>
			{/if}
		</details>

		<div class="actions">
			{#if !running}
				<button type="button" class="big" onclick={() => (source === 'tone' ? startTone() : startLive())} disabled={source === 'live' && !ix}>Start</button>
			{:else}
				{#if paused}
					<button type="button" class="big" onclick={resume}>Resume</button>
				{:else}
					<button type="button" class="big secondary" onclick={pause}>Pause</button>
				{/if}
				<button type="button" class="big secondary" onclick={stop}>Stop</button>
			{/if}
		</div>
		<p class="status" role="status">{status || (source === 'live' && loadFailed ? loadFailed : 'Ready.')}</p>
		{#if running}<p class="hint">{running === 'tone' ? `Test sounds: ${played} started, ${ended} ended.` : `Live calls: ${played} started, ${ended} played out.`}</p>{/if}
	</section>

	<section aria-labelledby="log-heading">
		<h2 id="log-heading">Results</h2>
		<label class="notes-label" for="notes">Your notes, for each way: music quieter, underneath or stopped; how many sounds you heard locked; the lock screen; the Silent switch.</label>
		<textarea id="notes" class="notes" rows="6" bind:value={notes} oninput={keepNotes}></textarea>
		<div class="actions">
			<button type="button" class="big" onclick={copy}>Copy results</button>
			{#if canShare}<button type="button" class="big secondary" onclick={share}>Share results</button>{/if}
			<button type="button" class="big ghost" onclick={clearLog}>Clear log</button>
		</div>
		{#if copied}<p class="status" role="status">{copied}</p>{/if}
		{#if unsaved}<p class="warn">This browser isn't keeping the log: copy it before you reload.</p>{/if}
		<details>
			<summary>The results as text</summary>
			<textarea bind:this={textBox} readonly rows="8" aria-label="The results as text" value={resultText()}></textarea>
		</details>
		<p class="hint">{entries.length} entries, newest first. Kept in this browser until cleared.</p>
		<ol class="log" aria-label="Log">
			{#each shown as e}
				<li class={e.kind}>{lineOf(e)}</li>
			{/each}
		</ol>
	</section>

	<audio bind:this={probeEl} playsinline aria-hidden="true"></audio>
</div>

<style>
	.lab {
		max-width: var(--panel-max);
	}
	h1 {
		margin: 0 0 var(--space-xs);
	}
	.where {
		display: inline-block;
		margin: 0 0 var(--space-sm);
		padding: var(--space-3xs) var(--space-sm);
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius-pill);
		font-size: var(--text-sm);
		font-weight: var(--weight-strong);
	}
	.where.standalone {
		background: var(--accent-soft);
		color: var(--accent-soft-fg);
	}
	.lead {
		margin: 0 0 var(--space-lg);
		color: var(--muted);
	}
	section {
		margin: 0 0 var(--space-xl);
		padding: var(--space-lg);
		background: var(--surface);
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius);
	}
	h2 {
		margin-top: 0;
	}
	.steps {
		margin: 0 0 var(--space-md);
		padding-left: var(--space-lg);
		line-height: var(--leading-loose);
	}
	.session {
		margin: 0 0 var(--space-md);
		font-weight: var(--weight-strong);
	}
	fieldset {
		margin: 0 0 var(--space-md);
		padding: 0;
		border: 0;
	}
	legend {
		margin-bottom: var(--space-xs);
		font-weight: var(--weight-strong);
	}
	.choice {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		min-height: var(--target-coarse);
		cursor: pointer;
	}
	.choice input {
		width: var(--icon-size);
		height: var(--icon-size);
		margin: 0;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-sm);
		margin-top: var(--space-md);
	}
	.big {
		flex: 1 1 auto;
		min-height: var(--target-coarse);
		font-size: var(--text-lg);
	}
	.status {
		margin: var(--space-md) 0 0;
		font-weight: var(--weight-strong);
	}
	.warn {
		margin: var(--space-md) 0 0;
		padding: var(--space-sm) var(--space-md);
		background: var(--warn-bg);
		color: var(--warn-fg);
		border-radius: var(--radius);
	}
	details {
		margin-top: var(--space-md);
	}
	summary {
		min-height: var(--target);
		cursor: pointer;
	}
	.notes-label {
		display: block;
		margin-bottom: var(--space-xs);
	}
	textarea {
		width: 100%;
		font-family: var(--font-mono);
		font-size: var(--text-xs);
	}
	.notes {
		font-family: inherit;
		font-size: var(--text-md);
	}
	.hint {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.log {
		margin: 0;
		padding: 0;
		list-style: none;
		font-family: var(--font-mono);
		font-size: var(--text-xs);
		overflow-wrap: anywhere;
	}
	.log li {
		padding: var(--space-3xs) 0;
		border-bottom: var(--border-width) solid var(--border);
	}
	.log li.error,
	.log li.rejected,
	.log li.stall,
	.log li.frozen,
	.log li.paused {
		color: var(--danger-text);
	}
	.log li.sound-start,
	.log li.sound-end,
	.log li.call-start,
	.log li.call-end,
	.log li.session {
		font-weight: var(--weight-strong);
	}
</style>
