<script lang="ts">
	// THROWAWAY (issue #201): the iPhone test page, /lab/iphone. Not in the
	// menu and not a page of the app (R84): a friend with an iPhone opens it
	// on production's preview to find out what iOS lets a home-screen web app
	// do, and the results decide what the PWA can promise. Remove it, with
	// static/lab/ and src/lib/lab/, once they're in.
	//
	// It plays calls one after another with no press between them, as live
	// listening does: recent calls of every public talkgroup (the Recent
	// calls page's API) through the site's own replay (replay.svelte.ts),
	// optionally carried by an <audio> element, or the recordings straight
	// in an <audio> element; with or without 20-40 s of silence between
	// calls. Or the dock's live player itself. It sets the Media Session
	// (lock screen, Control Centre), and logs what happens with times, kept
	// in this browser so it lasts a reload, to copy or share as text.
	//
	// It reads only the public API (catalogue, recent calls, recordings, the
	// live feed): nothing of the admin's.
	import { onDestroy, onMount, untrack } from 'svelte';
	import { usePlayer } from '#lib/audio/context.ts';
	import { Replay } from '#lib/audio/replay.svelte.ts';
	import type { CallInfo } from '#lib/audio/player.svelte.ts';
	import { listeningState } from '#lib/listening/state.svelte.ts';
	import { find, indexOf, resolve, type Catalogue, type Index } from '#lib/listening/set.ts';
	import { sendListeningSet, type LiveTalkgroup } from '#lib/live/listening-set.ts';
	import { callInfoOf, requestOf, type RecentCall, type RecentPage } from '#lib/recent/search.ts';
	import { appended, gapMs, lineOf, logText, readLog, standaloneText, writeLog, type LogEntry, type Store } from '#lib/lab/iphone-log.ts';
	import { installProbe, playEl, watchElement, type Probe } from '#lib/lab/iphone-audio.ts';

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
	let entries: LogEntry[] = $state(readLog(store));
	let unsaved = $state(false);
	// Untracked: the effects below log, and mustn't depend on the log itself.
	function log(kind: string, text: string) {
		untrack(() => {
			entries = appended(entries, { at: Date.now(), kind, text });
			unsaved = !writeLog(store, entries);
		});
	}
	const shown = $derived(entries.slice(-300).reverse());

	// ---- Where it runs -------------------------------------------------
	const nav = navigator as Navigator & { standalone?: boolean; audioSession?: { type: string } };
	const displayStandalone = matchMedia('(display-mode: standalone)').matches;
	const standalone = !!nav.standalone || displayStandalone;
	const where = standaloneText(nav.standalone, displayStandalone);
	const probeEl = document.createElement('audio');
	const canPlay = ['audio/ogg; codecs=opus', 'audio/ogg', 'audio/webm; codecs=opus', 'audio/mp4; codecs=opus', 'audio/mp4']
		.map((t) => `${t}: ${probeEl.canPlayType(t) || 'no'}`)
		.join('; ');
	const features = [
		`mediaSession ${'mediaSession' in navigator ? 'yes' : 'no'}`,
		`WebCodecs AudioDecoder ${typeof globalThis.AudioDecoder === 'function' ? 'yes' : 'no'}`,
		`createMediaStreamDestination ${typeof AudioContext === 'function' && 'createMediaStreamDestination' in AudioContext.prototype ? 'yes' : 'no'}`,
		`audioSession ${nav.audioSession ? `yes (type ${nav.audioSession.type})` : 'no'}`
	].join('; ');
	const heading = () => [
		'RadioArchive iPhone test (issue #201)',
		`copied ${new Date().toString()}`,
		`running: ${where}`,
		`user agent: ${navigator.userAgent}`,
		`can play: ${canPlay}`,
		`has: ${features}`
	];

	// ---- Choices -------------------------------------------------------
	type Mode = 'recent' | 'live';
	type Engine = 'site' | 'routed' | 'element';
	let mode: Mode = $state('recent');
	let engine: Engine = $state('site');
	let gaps = $state(false);
	let liveRouted = $state(false);
	let liveScope: 'set' | 'all' = $state(listening.saved.length ? 'set' : 'all');
	let playbackSession = $state(false);
	const engineName: Record<Engine, string> = {
		site: "the site's player (Web Audio, as the dock plays today)",
		routed: "the site's player carried by an audio element",
		element: 'the recording file in an audio element'
	};

	// ---- What's playing ------------------------------------------------
	let ix: Index | undefined = $state();
	let calls: RecentCall[] = $state([]);
	let loadFailed = $state('');
	let running: Mode | undefined = $state();
	let paused = $state(false);
	let status = $state('');
	let at = 0;
	let played = 0;
	let gapTimer: ReturnType<typeof setTimeout> | undefined;
	let skipping = false;
	let pausedByUs = false;
	let current: CallInfo | undefined;
	let replay: Replay | undefined;
	/** Recordings play here in the audio-element mode. */
	let callEl: HTMLAudioElement;
	/** The site's audio plays through here when routed. */
	let routeEl: HTMLAudioElement;
	let probe: Probe | undefined;
	let elStarted = false;

	const short = (id: string) => id.slice(0, 8);
	const tgOf = (i: CallInfo) => `${i.talkgroup.name} (TG ${i.talkgroup.label || i.talkgroup.id})`;

	async function loadCatalogue() {
		try {
			const r = await fetch('/api/v1/catalogue', { headers: { Accept: 'application/json' } });
			if (!r.ok) throw new Error(`HTTP ${r.status}`);
			ix = indexOf((await r.json()) as Catalogue);
		} catch (e) {
			loadFailed = `Couldn't load the talkgroups (${String(e)}).`;
			log('error', `catalogue: ${String(e)}`);
		}
	}

	/** The recent calls of every public talkgroup that have a recording, newest first. */
	async function loadCalls(): Promise<boolean> {
		try {
			const { url, init } = requestOf({}, undefined, 40);
			const r = await fetch(url, init);
			if (!r.ok) throw new Error(`HTTP ${r.status}`);
			const page = (await r.json()) as RecentPage;
			calls = page.calls.filter((c) => c.recording && !c.in_progress);
			log('load', `${calls.length} recent calls with recordings`);
			return calls.length > 0;
		} catch (e) {
			loadFailed = `Couldn't load recent calls (${String(e)}).`;
			log('error', `recent calls: ${String(e)}`);
			return false;
		}
	}

	// ---- The Media Session (lock screen, Control Centre) ---------------
	const session = 'mediaSession' in navigator ? navigator.mediaSession : undefined;

	function setMeta(info: CallInfo | undefined, waiting = '') {
		if (!session) return;
		try {
			if (!info) {
				session.metadata = waiting ? new MediaMetadata({ title: waiting, artist: 'RadioArchive', album: 'iPhone test', artwork: [{ src: abs('/lab/icon-512.png'), sizes: '512x512', type: 'image/png' }] }) : null;
				return;
			}
			const art = info.artwork ?? (ix ? find(ix, { system: info.system?.id, id: info.talkgroup.id })?.artwork : undefined);
			const unit = info.unit ? `, ${info.unit.name}` : '';
			session.metadata = new MediaMetadata({
				title: info.talkgroup.name,
				artist: `TG ${info.talkgroup.label || info.talkgroup.id}${unit}`,
				album: 'RadioArchive',
				artwork: art ? [{ src: abs(art.url), sizes: '512x512' }] : [{ src: abs('/lab/icon-512.png'), sizes: '512x512', type: 'image/png' }]
			});
			log('session', `metadata: ${info.talkgroup.name}; artwork: ${art ? art.url : 'the app icon'}`);
		} catch (e) {
			log('error', `mediaSession metadata: ${String(e)}`);
		}
	}
	const abs = (u: string) => new URL(u, location.href).href;
	function sessionState(s: MediaSessionPlaybackState) {
		try {
			if (session) session.playbackState = s;
		} catch {
			// Not settable here.
		}
	}

	function installSession() {
		if (!session) return log('env', 'no Media Session in this browser');
		const handlers: [MediaSessionAction, () => void][] = [
			['play', () => resume()],
			['pause', () => pause()],
			['stop', () => stop()],
			['nexttrack', () => next()],
			['previoustrack', () => log('media-key', '(previous: nothing to do here; logged only)')]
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

	// ---- Recent calls, one after another -------------------------------
	function setAudioSession() {
		if (!nav.audioSession) return;
		try {
			nav.audioSession.type = playbackSession ? 'playback' : 'auto';
			log('env', `navigator.audioSession.type = ${nav.audioSession.type}`);
		} catch (e) {
			log('error', `audioSession: ${String(e)}`);
		}
	}

	/** Start: call it from the press, so audio may start. */
	function startRecent() {
		if (!calls.length || !ix) return;
		stop();
		quietDock();
		setAudioSession();
		running = 'recent';
		paused = false;
		played = 0;
		at = 0;
		log('start', `recent calls via ${engineName[engine]}, ${gaps ? 'with 20-40 s gaps' : 'no gaps'}; ${where}`);
		if (engine !== 'element') {
			if (probe) probe.route = engine === 'routed';
			replay = new Replay();
			replay.onend = () => {
				if (replay?.failure) log('error', `replay: ${replay.failure}`);
				afterCall();
			};
		}
		playAt(0);
		sessionState('playing');
	}

	function playAt(i: number) {
		const c = calls[i];
		if (!c?.recording || !ix || running !== 'recent') return;
		const info = callInfoOf(ix, c);
		current = info;
		played++;
		status = `Call ${played}: ${tgOf(info)}`;
		log('next', `call ${played} (${short(c.id)}): ${tgOf(info)}, ${Math.round((c.duration_ms ?? 0) / 1000)} s, ${document.visibilityState}`);
		setMeta(info);
		if (engine === 'element') {
			elStarted = false;
			pausedByUs = false;
			callEl.src = c.recording.url;
			void playEl(callEl, log, 'call element');
		} else {
			replay!.play(info, c.recording.url);
		}
	}

	/** A call has ended (or failed): the next one, after a gap if chosen. */
	function afterCall() {
		if (running !== 'recent') return;
		current = undefined;
		if (skipping || !gaps) {
			skipping = false;
			void advance();
			return;
		}
		const ms = gapMs(Math.random());
		status = `Waiting ${Math.round(ms / 1000)} s before the next call…`;
		log('gap', `${Math.round(ms / 1000)} s of silence before the next call (${document.visibilityState})`);
		setMeta(undefined, 'Waiting for the next call');
		const planned = Date.now() + ms;
		gapTimer = setTimeout(() => {
			gapTimer = undefined;
			const late = Date.now() - planned;
			if (late > 2000) log('frozen', `the gap's timer fired ${Math.round(late / 1000)} s late`);
			void advance();
		}, ms);
	}

	async function advance() {
		if (running !== 'recent' || paused) return;
		at++;
		if (at >= calls.length) {
			log('load', 'end of the list: loading recent calls again');
			if (!(await loadCalls())) return stop();
			at = 0;
		}
		playAt(at);
	}

	/** The dock's own listening or replay stops first, so only this test plays. */
	function quietDock() {
		if (player.phase !== 'stopped') {
			log('stop', "the dock's player was listening: stopped it");
			player.stop();
		}
		player.replay.stop();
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
		setAudioSession();
		const set = liveSet();
		if (!set.length) {
			log('error', 'live: the listening set is empty here; choose "every public talkgroup"');
			return;
		}
		if (probe) probe.route = liveRouted;
		running = 'live';
		paused = false;
		log('start', `live via the dock's player${liveRouted ? ', carried by an audio element' : ''}; ${set.length} talkgroups (${liveScope === 'set' ? 'your listening set' : 'every public talkgroup'}); ${where}`);
		sendListeningSet(set);
		void player.start();
		sessionState('playing');
		status = 'Listening live: calls play as they come.';
	}

	// What the live player is doing.
	let liveCall = '';
	$effect(() => {
		const p = player.playing;
		if (running !== 'live') return;
		const id = p?.callId ?? '';
		if (id === liveCall) return;
		liveCall = id;
		if (p) {
			status = `Live: ${tgOf(p)}`;
			setMeta(p);
		} else {
			status = 'Listening live: waiting for a call.';
			setMeta(undefined, 'Listening live');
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
		pausedByUs = true;
		clearTimeout(gapTimer);
		gapTimer = undefined;
		if (running === 'live') void player.pause();
		else if (engine === 'element') callEl.pause();
		else {
			void probe?.last?.suspend();
			if (engine === 'routed') routeEl.pause();
		}
		sessionState('paused');
		status = 'Paused.';
	}

	function resume() {
		if (!running || !paused) return;
		paused = false;
		pausedByUs = false;
		sessionState('playing');
		if (running === 'live') {
			void player.resume();
			status = 'Listening live.';
			return;
		}
		if (!current) return void advance();
		status = `Call ${played}: ${tgOf(current)}`;
		if (engine === 'element') void playEl(callEl, log, 'call element (resume)');
		else void probe?.last?.resume().catch(() => undefined);
	}

	function next() {
		if (!running) return;
		if (running === 'live') return player.skip();
		clearTimeout(gapTimer);
		gapTimer = undefined;
		paused = false;
		if (!current) return void advance();
		log('skip', `skipped ${tgOf(current)}`);
		if (engine === 'element') {
			pausedByUs = true;
			callEl.pause();
			current = undefined;
			void advance();
		} else {
			skipping = true;
			replay?.stop();
		}
	}

	function stop() {
		const was = running;
		running = undefined;
		paused = false;
		clearTimeout(gapTimer);
		gapTimer = undefined;
		current = undefined;
		if (replay) {
			replay.onend = undefined;
			replay.stop();
			replay = undefined;
		}
		pausedByUs = true;
		callEl?.pause();
		callEl?.removeAttribute('src');
		if (was === 'live') {
			player.stop();
			// The live feed hears the listening set again, not the test's.
			if (ix) sendListeningSet(resolve(ix, listening.saved).map((r) => ({ system: r.talkgroup.system, id: r.talkgroup.id })));
		}
		if (probe) probe.route = false;
		if (was) log('stop', `stopped (${was})`);
		setMeta(undefined);
		sessionState('none');
		status = '';
	}

	// ---- Copying the results -------------------------------------------
	let copied = $state('');
	let textBox: HTMLTextAreaElement | undefined = $state();
	const resultText = () => logText(entries, heading());
	async function copy() {
		const text = resultText();
		try {
			await navigator.clipboard.writeText(text);
			copied = 'Copied. Paste it into a message to the owner.';
			return;
		} catch {
			// Fall back to selecting it.
		}
		if (textBox) {
			textBox.value = text;
			textBox.select();
			try {
				copied = document.execCommand('copy') ? 'Copied. Paste it into a message to the owner.' : "Couldn't copy: the text is selected below; copy it by hand.";
			} catch {
				copied = "Couldn't copy: the text is selected below; copy it by hand.";
			}
		}
	}
	const canShare = typeof navigator.share === 'function';
	async function share() {
		try {
			await navigator.share({ title: 'RadioArchive iPhone test results', text: resultText() });
		} catch (e) {
			if ((e as Error)?.name !== 'AbortError') copied = `Couldn't share (${String(e)}). Use Copy results.`;
		}
	}
	function clearLog() {
		if (!confirm('Clear the log? Copy it first if it holds results.')) return;
		entries = [];
		unsaved = !writeLog(store, entries);
		log('env', `log cleared; ${where}`);
	}

	// ---- What the page and the audio do --------------------------------
	const offs: (() => void)[] = [];
	function on(target: EventTarget, name: string, f: (e: Event) => void) {
		target.addEventListener(name, f);
		offs.push(() => target.removeEventListener(name, f));
	}
	type Announced = CustomEvent<{ call_id?: string; path?: string; source?: string; replay?: boolean; frames?: number; peak?: number; how?: string }>;
	const whose = (d: Announced['detail']) => (d.replay ? 'replay' : 'live player');

	onMount(() => {
		log('env', `page opened: ${location.pathname}; ${where}`);
		log('env', `user agent: ${navigator.userAgent}`);
		log('env', `can play: ${canPlay}`);
		log('env', `has: ${features}`);
		probe = installProbe(log, routeEl);
		installSession();

		on(document, 'visibilitychange', () => log('visibility', `${document.visibilityState}${running ? ` (while ${running}${paused ? ', paused' : ''})` : ''}`));
		on(window, 'pagehide', (e) => log('pagehide', `persisted=${(e as PageTransitionEvent).persisted}`));
		on(window, 'pageshow', (e) => log('pageshow', `persisted=${(e as PageTransitionEvent).persisted}`));
		on(document, 'freeze', () => log('lifecycle', 'freeze'));
		on(document, 'resume', () => log('lifecycle', 'resume'));
		on(window, 'online', () => log('network', 'online'));
		on(window, 'offline', () => log('network', 'offline'));
		on(window, 'radioarchive:first-frame', (e) => {
			const d = (e as Announced).detail;
			log('call-start', `${short(d.call_id ?? '')} first audio (${whose(d)}, decoder ${d.path}, ${d.source}; ${document.visibilityState})`);
		});
		on(window, 'radioarchive:played', (e) => {
			const d = (e as Announced).detail;
			log('call-end', `${short(d.call_id ?? '')} played out (${whose(d)}, ${d.frames} frames, peak ${(d.peak ?? 0).toFixed(3)}; ${document.visibilityState})`);
		});
		on(window, 'radioarchive:ended', (e) => {
			const d = (e as Announced).detail;
			log('call-end', `${short(d.call_id ?? '')} stopped: ${d.how} (${whose(d)})`);
		});

		// The recording in an element.
		offs.push(watchElement(callEl, 'call element', log, () => pausedByUs));
		on(callEl, 'playing', () => {
			if (elStarted || !current) return;
			elStarted = true;
			log('call-start', `${short(current.callId)} element playing (${document.visibilityState})`);
		});
		on(callEl, 'ended', () => {
			if (!current) return;
			log('call-end', `${short(current.callId)} element ended (${document.visibilityState})`);
			afterCall();
		});
		on(callEl, 'error', () => {
			if (running === 'recent' && engine === 'element' && current) afterCall();
		});
		offs.push(watchElement(routeEl, 'route element', log, () => pausedByUs || !running));

		// Whether the page's timers stop: iOS freezes a page it has
		// suspended, and the gap shows here.
		let lastTick = Date.now();
		const ticker = setInterval(() => {
			const now = Date.now();
			if (now - lastTick > 15_000) log('frozen', `the page's timers were held up about ${Math.round((now - lastTick) / 1000)} s (${document.visibilityState})`);
			lastTick = now;
		}, 5000);
		offs.push(() => clearInterval(ticker));

		void loadCatalogue().then(() => loadCalls());
	});

	onDestroy(() => {
		stop();
		for (const off of offs) off();
		probe?.uninstall();
		if (session)
			for (const a of ['play', 'pause', 'stop', 'nexttrack', 'previoustrack'] as MediaSessionAction[]) {
				try {
					session.setActionHandler(a, null);
				} catch {
					// Not supported.
				}
			}
	});
</script>

<svelte:head>
	<title>iPhone test · RadioArchive</title>
	<!-- Add to Home Screen, for this test only (#201): not the app's own. -->
	<link rel="manifest" href="/lab/manifest.json" crossorigin="use-credentials" />
	<link rel="apple-touch-icon" href="/lab/icon-180.png" />
	<meta name="apple-mobile-web-app-capable" content="yes" />
	<meta name="mobile-web-app-capable" content="yes" />
	<meta name="apple-mobile-web-app-title" content="RadioArchive" />
	<meta name="apple-mobile-web-app-status-bar-style" content="default" />
</svelte:head>

<div class="lab">
	<h1>iPhone test</h1>
	<p class="where" class:standalone>{standalone ? 'Running from the home screen' : 'Running in the browser'}</p>
	<p class="lead">A throwaway test page (issue #201): what an iPhone lets this site do. Thank you for trying it.</p>

	<section aria-labelledby="steps-heading">
		<h2 id="steps-heading">What to try</h2>
		<ol class="steps">
			<li>Volume up. Note whether the side switch is on Silent.</li>
			<li>Press <strong>Start</strong>. Calls play one after another.</li>
			<li>Lock the screen for 5 minutes. Does it keep playing?</li>
			<li>Lock screen and Control Centre: is the call shown, with its picture? Try play, pause and next.</li>
			<li>Switch to another app for a few minutes, then come back.</li>
			<li>Repeat with the 20–40 s wait ticked, and each way of playing.</li>
			<li><strong>Copy results</strong> (or Share) and send them to the owner.</li>
			<li>Share → <strong>Add to Home Screen</strong>, open it from the icon and repeat. Sign in if asked, and note whether that works. It keeps its own log: send both.</li>
		</ol>
	</section>

	<section aria-labelledby="play-heading">
		<h2 id="play-heading">Play</h2>
		<fieldset>
			<legend>What to play</legend>
			<label class="choice"><input type="radio" bind:group={mode} value="recent" disabled={!!running} /> Recent calls, one after another</label>
			<label class="choice"><input type="radio" bind:group={mode} value="live" disabled={!!running} /> Live, as the Listen page plays</label>
		</fieldset>

		{#if mode === 'recent'}
			<fieldset>
				<legend>How to play them</legend>
				<label class="choice"><input type="radio" bind:group={engine} value="site" disabled={!!running} /> The site's player (as today)</label>
				<label class="choice"><input type="radio" bind:group={engine} value="routed" disabled={!!running} /> The site's player through an audio element</label>
				<label class="choice"><input type="radio" bind:group={engine} value="element" disabled={!!running} /> The recording file in an audio element</label>
			</fieldset>
			<label class="choice"><input type="checkbox" bind:checked={gaps} disabled={!!running} /> Wait 20–40 s between calls, like a quiet night</label>
		{:else}
			<fieldset>
				<legend>Talkgroups</legend>
				<label class="choice"><input type="radio" bind:group={liveScope} value="set" disabled={!!running} /> Your listening set ({listening.saved.length})</label>
				<label class="choice"><input type="radio" bind:group={liveScope} value="all" disabled={!!running} /> Every public talkgroup</label>
			</fieldset>
			<label class="choice"><input type="checkbox" bind:checked={liveRouted} disabled={!!running} /> Through an audio element</label>
		{/if}
		{#if nav.audioSession}
			<label class="choice"><input type="checkbox" bind:checked={playbackSession} disabled={!!running} /> Tell iOS this is playback (audioSession)</label>
		{/if}

		<div class="actions">
			{#if !running}
				<button type="button" class="big" onclick={() => (mode === 'recent' ? startRecent() : startLive())} disabled={!ix || (mode === 'recent' && !calls.length)}>Start</button>
			{:else}
				{#if paused}
					<button type="button" class="big" onclick={resume}>Resume</button>
				{:else}
					<button type="button" class="big secondary" onclick={pause}>Pause</button>
				{/if}
				<button type="button" class="big secondary" onclick={next}>Next</button>
				<button type="button" class="big secondary" onclick={stop}>Stop</button>
			{/if}
		</div>
		<p class="status" role="status">{status || (loadFailed ? loadFailed : !ix || (!calls.length && mode === 'recent') ? 'Loading calls…' : 'Ready.')}</p>
	</section>

	<section aria-labelledby="log-heading">
		<h2 id="log-heading">Results</h2>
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

	<!-- The audio elements: one plays recordings, the other carries the site's Web Audio when routed. -->
	<audio bind:this={callEl} preload="auto" playsinline></audio>
	<audio bind:this={routeEl} playsinline></audio>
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
		margin: 0;
		padding-left: var(--space-lg);
		line-height: var(--leading-loose);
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
	textarea {
		width: 100%;
		font-family: var(--font-mono);
		font-size: var(--text-xs);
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
	.log li.call-start,
	.log li.call-end {
		font-weight: var(--weight-strong);
	}
</style>
