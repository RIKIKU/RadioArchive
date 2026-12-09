<script lang="ts">
	// ArchiveUx's tokens and base styles (R80), before every style of the
	// app's own. The app has no tokens of its own (ArchiveUx rule 1.6).
	import 'archiveux/archiveux.css';
	// ArchiveUx's frame (R81): the side menu on desktops, the bottom bar on
	// phones, and the account menu, where the look and theme are chosen
	// (R82) signed in or out, and where a listener signs in to save their
	// preferences (R103, R110; ADR 0009). Beside PagerArchive, the app
	// switcher to it (R102; ADR 0056). The dock, "Player", holds the player's controls
	// (R44, R81; ADR 0012, 0051) on every page, and the live feed's notices
	// sit above it; what's playing is at the top of the page (R45, R113).
	import { AccountMenu, BottomBar, Frame, Menu } from 'archiveux/components';
	import { onDestroy, onMount } from 'svelte';
	import { Player } from '#lib/audio/player.svelte.ts';
	import { Avoid } from '#lib/audio/avoid.svelte.ts';
	import AvoidToast from '#lib/audio/AvoidToast.svelte';
	import Dock from '#lib/audio/Dock.svelte';
	import NowPlaying from '#lib/audio/NowPlaying.svelte';
	import { providePlayer } from '#lib/audio/context.ts';
	import { provideAccount } from '#lib/account/context.ts';
	import { keyOf } from '#lib/listening/set.ts';
	import { page } from '$app/state';
	import { replaceState } from '$app/navigation';
	import { accountLook, accountTheme, current, setLook, setTheme, sharedDomain, type Look, type Theme } from '#lib/look.ts';
	import { alertsOn, setAlerts } from '#lib/playback.ts';
	import { listeningState } from '#lib/listening/state.svelte.ts';
	import { compareSets, indexOf, type Catalogue, type Index } from '#lib/listening/set.ts';
	import SetDifferences from '#lib/listening/SetDifferences.svelte';
	import { Account } from '#lib/account/account.svelte.ts';
	import { hopURL, mark, mayCheck } from '#lib/account/silent.ts';
	import { basketState } from '#lib/basket/state.svelte.ts';
	import { dockIcons } from '#lib/audio/icons.ts';
	import { passkeyAddFrom, type Profile } from '#lib/account/profile.ts';
	import { adminGroup, adminPages } from '#lib/admin/menu.ts';
	import { refreshWaiting, waiting } from '#lib/requests/waiting.svelte.ts';
	import { tryingAgain } from '#lib/limits.ts';
	import { NoticeDismissal } from '#lib/live/dismissal.svelte.ts';
	import TimedNotice from '#lib/live/TimedNotice.svelte';
	// The home-screen app on an iPhone or iPad (R127; ADR 0071): the lock
	// screen's controls, the install hint in Safari, and Resume listening
	// after iOS has closed the app.
	import { mediaSession } from '#lib/audio/media-session.svelte.ts';
	import InstallHint from '#lib/homescreen/InstallHint.svelte';
	import { ResumeListening } from '#lib/homescreen/resume.svelte.ts';
	import { appleMobile, standalone, whereNow } from '#lib/homescreen/platform.ts';
	// From the home screen on a phone (R129; ADR 0075): Live and Recent calls
	// as two screens under a tab row, as the Android app has them, with the
	// dock at the foot of both. Both pages are drawn here, side by side, so
	// a swipe keeps each one's place; every other page, and every browser
	// tab, is the site as it is.
	import { Icon } from 'archiveux/components';
	import { MediaQuery } from 'svelte/reactivity';
	import { goto } from '$app/navigation';
	import Screens from '#lib/homescreen/Screens.svelte';
	import { hasScreens, screenOf, screenPaths, type Screen } from '#lib/homescreen/screens.ts';
	import { followThemeColour } from '#lib/homescreen/theme-colour.ts';
	import ListenPage from './+page.svelte';
	import RecentPage from './recent/+page.svelte';

	let { children } = $props();

	// The server sent the page in the saved look and theme; start from those.
	const sent = current();
	let look: Look = $state(sent.look);
	let theme: Theme = $state(sent.theme);
	// Playback settings (R48): alert sounds, off by default.
	let alerts = $state(alertsOn());

	const listening = listeningState();
	// The download basket (R64; ADR 0018), saved with the set (R110).
	const basket = basketState();

	// The recorder notice, once put away, stays away for the browser
	// session until the server says it's off (R15; ADR 0050).
	const dismissal = new NoticeDismissal();

	// The player, in the dock. Priority marks are the saved set's (R43).
	const player = new Player({
		isPriority: (t) => listening.saved.some((e) => e.priority && keyOf(e) === keyOf(t)),
		alerts: () => alerts,
		noticeOff: (kind) => {
			if (kind === 'recorders') dismissal.ended();
		}
	});
	onDestroy(() => {
		player.stop();
		player.replay.stop();
	});
	providePlayer(player);
	// Avoid (ADR 0055): the dock's button, and its toast with Undo in the
	// notice place.
	const avoid = new Avoid(player, listening);

	// The lock screen's play, pause and next, and the call playing on it,
	// where an element carries the audio (an iPhone or iPad).
	mediaSession(player);
	// On an iPhone or iPad, live listening is noted while it's on, every
	// minute and as the page is hidden, so the dock offers Resume listening
	// if iOS closes the app; Stop listening clears it (the dock).
	const resume = new ResumeListening(appleMobile(whereNow()));
	$effect(() => {
		if (player.phase !== 'listening') return;
		const note = () => resume.listening();
		note();
		const timer = setInterval(note, 60_000);
		const hidden = () => {
			if (document.visibilityState === 'hidden') note();
		};
		document.addEventListener('visibilitychange', hidden);
		window.addEventListener('pagehide', note);
		return () => {
			clearInterval(timer);
			document.removeEventListener('visibilitychange', hidden);
			window.removeEventListener('pagehide', note);
		};
	});

	function chooseAlerts(on: boolean) {
		alerts = on;
		setAlerts(on);
		acct.changed();
	}
	const acct = new Account({
		listening,
		basket,
		look: () => look,
		theme: () => theme,
		alerts: () => alerts,
		apply(p: Profile) {
			// Beside PagerArchive the shared look cookie wins over the
			// account's (R104; ADR 0056): a look chosen there since is kept,
			// and saved to the account.
			look = accountLook(p.look, sharedDomain() !== undefined, document.cookie);
			setLook(look);
			if (look !== (p.look ?? 'harbour')) setTimeout(() => acct.changed());
			// The theme the same way (ArchiveUx 0.7.0).
			theme = accountTheme(p.theme, sharedDomain() !== undefined, document.cookie);
			setTheme(theme);
			if (theme !== (p.theme ?? 'system')) setTimeout(() => acct.changed());
			alerts = p.alerts;
			setAlerts(alerts);
		}
	});
	// For a call's link to its reception, for admins (ADR 0073).
	provideAccount(acct);

	// The account menu's choices: shown at once, and saved.
	function chooseTheme(t: Theme) {
		theme = t;
		setTheme(t);
		acct.changed();
	}
	function chooseLook(l: Look) {
		setLook(l);
		acct.changed();
	}

	// What a sign-in or sign-out came back to say, once.
	type Notice = 'signin-failed' | 'signin-unavailable' | 'signin-disabled' | 'signin-not-pagerarchive' | 'signed-out' | 'signed-out-here';
	let notice: Notice | undefined = $state();
	function readNotice() {
		const url = new URL(page.url.href);
		const p = url.searchParams;
		if (p.get('signin') === 'failed') notice = 'signin-failed';
		else if (p.get('signin') === 'unavailable') notice = 'signin-unavailable';
		else if (p.get('signin') === 'disabled') notice = 'signin-disabled';
		// Beside PagerArchive, only its users and radio admins (ADR 0066).
		else if (p.get('signin') === 'not_pagerarchive') notice = 'signin-not-pagerarchive';
		else if (p.get('signed_out') === '1') notice = p.get('authentik') === 'unreachable' ? 'signed-out-here' : 'signed-out';
		if (!notice) return;
		for (const k of ['signin', 'signed_out', 'authentik']) p.delete(k);
		try {
			replaceState(url, page.state);
		} catch {
			// The router isn't ready: the address keeps it.
		}
	}

	// The prompt's comparison: the account's set against this browser's, as
	// the catalogue shows them. Counts and a folded few names, never the
	// whole set (R41).
	let offerIx: Index | undefined = $state();
	$effect(() => {
		if (!acct.offer) return;
		fetch('/api/v1/catalogue', { headers: { Accept: 'application/json' } })
			.then((r) => (r.ok ? r.json() : Promise.reject(r.status)))
			.then((c: Catalogue) => (offerIx = indexOf(c)))
			.catch(() => (offerIx = undefined));
	});
	const compared = $derived(offerIx && acct.offer ? compareSets(offerIx, acct.offer.talkgroups, listening.saved) : undefined);

	// The silent sign-in check (R103; ADR 0066): beside PagerArchive, at a
	// browser session's first page, once the account says nobody's signed
	// in, one prompt=none hop to Authentik and back to this address. The
	// page under the frame waits for the account's answer, so a link's
	// parameters (a fireground link's, a share or a call link's) are read
	// once, after the hop, never before it as well. Listening is never held
	// up longer: an account slow to answer, or listening already started,
	// means no hop.
	let checking = $state(
		mayCheck({ combined: !!document.documentElement.dataset.pagerarchiveUrl, cookie: document.cookie, pathname: location.pathname, search: location.search }) &&
			mark(document, location.protocol === 'https:')
	);

	onMount(() => {
		readNotice();
		const loaded = acct.load();
		if (!checking) return;
		const giveUp = setTimeout(() => (checking = false), 3000);
		void loaded.then(() => {
			clearTimeout(giveUp);
			if (checking && acct.mode === 'signed-out' && acct.signin && player.phase === 'stopped') {
				location.replace(hopURL(location.pathname, location.search, location.hash));
				return;
			}
			checking = false;
		});
	});

	const n = (x: number) => x.toLocaleString('en-AU');
	const plural = (x: number, one: string) => `${n(x)} ${one}${x === 1 ? '' : 's'}`;
	/** One side of the prompt: "1,200 talkgroups (10 priority) and 3 calls in its basket". */
	const holds = (s: { count: number; priority: number }, calls: number) =>
		`${plural(s.count, 'talkgroup')}${s.priority ? ` (${n(s.priority)} priority)` : ''}${calls ? ` and ${plural(calls, 'call')} in its basket` : ''}`;
	const signInHref = $derived(`/auth/signin?return=${encodeURIComponent(page.url.pathname + page.url.search)}`);
	const who = $derived(acct.who ? { name: acct.who.name, email: acct.who.email } : null);

	// R84's pages, as they arrive: Listen, Recent calls and Basket, with how
	// many calls the basket holds as a quiet pill. The phone's bottom bar
	// says Recent.
	const held = $derived(basket.basket.calls.length);
	const top = $derived([
		{ href: '/', label: 'Listen', icon: 'play', text: 'Live calls from your listening set' },
		{ href: '/recent', label: 'Recent calls', icon: 'clock', text: 'Search and replay the archive' },
		{ href: '/basket', label: 'Basket', svg: dockIcons.basket, text: 'Calls to download', count: held, quiet: true, says: held ? `, ${held} ${held === 1 ? 'call' : 'calls'}` : undefined }
	]);
	const bar = $derived([top[0], { ...top[1], label: 'Recent' }, top[2]]);
	const brand = { name: 'RadioArchive', mark: 'RA', href: '/' };
	// The app switcher (R102; ArchiveUx ADR 0002, decision 9; ADR 0056): with
	// PAGERARCHIVE_URL set the server names PagerArchive on the page, and the
	// top bar links to it, in the same tab, for everyone who can reach the
	// radio. Standalone, none. It shows PagerArchive's icon, a pager
	// (ArchiveUx 0.8.0): on phones the icon alone, named "Switch to Pager"
	// with the name as its tooltip; on desktops the icon and the name. The
	// pager is the frame's own icon since ArchiveUx 0.8.1 (first drawn here).
	const root = document.documentElement.dataset;
	const otherApp = root.pagerarchiveUrl ? { name: root.pagerarchiveName || 'Pager', href: root.pagerarchiveUrl, icon: 'pager' } : null;

	// R84's Admin section (ADR 0027), for an admin only: a group of the side
	// menu, and on phones a group of the bottom bar's More. It opens
	// nothing by itself: each admin page follows the admin API's answer.
	// Alias requests carry how many wait for review (ADR 0077), asked as an
	// admin's page opens and every minute.
	const groups = $derived(
		acct.who?.admin
			? [adminGroup(adminPages.map((p) => (p.href === '/admin/requests' && waiting.n ? { ...p, count: waiting.n, says: `, ${waiting.n} waiting` } : p)))]
			: []
	);
	$effect(() => {
		if (!acct.who?.admin) return;
		void page.url.pathname;
		refreshWaiting();
		const timer = setInterval(refreshWaiting, 60_000);
		return () => clearInterval(timer);
	});
	let opened: Record<string, boolean> = $state({});
	// How tall the notices are, for the room kept for them at the page's foot.
	let noticeRoom = $state(0);

	// The home-screen app (R129; ADR 0075). app.html marks the root
	// data-standalone before the first paint, by the same rule; the layout
	// marks it data-screens while the two screens show, for the frame's dock
	// and notices, which then have no bottom bar under them.
	const app = standalone(whereNow());
	const phone = new MediaQuery('max-width: 47.99rem');
	const screened = $derived(hasScreens(app, phone.current, page.url.pathname));
	const screen = $derived(screenOf(page.url.pathname) ?? 'live');
	$effect(() => {
		document.documentElement.toggleAttribute('data-screens', screened);
		return () => document.documentElement.removeAttribute('data-screens');
	});
	// The status bar takes the page's colour, from the home screen only.
	$effect(() => {
		if (app) return followThemeColour();
	});
	// Recent calls keeps its filters while Live is in view: they're its
	// address, the last one it had.
	let lastRecent = new URL(screenPaths.recent, location.href);
	const recentAt = $derived.by(() => {
		if (page.url.pathname === screenPaths.recent && page.url.href !== lastRecent.href) lastRecent = new URL(page.url.href);
		return lastRecent;
	});
	// A tab or a swipe: Recent calls is a step forward from Live, so Back
	// there returns to Live, as on Android; Live from Recent calls goes back
	// that step when it was one, else forward to Live.
	function choose(s: Screen) {
		if (s === screen) return;
		if (s === 'recent') void goto(`${screenPaths.recent}${recentAt.search}`, { state: { fromLive: true }, reset: false });
		else if (page.state.fromLive) history.back();
		else void goto(screenPaths.live, { reset: false });
	}
</script>

{#snippet prompts()}
	<!-- The first sign-in's one question (R41; ADR 0009), above everything,
	     its buttons straight under a line of counts: the sets themselves can
	     be thousands of talkgroups, so only what differs is shown, folded. -->
	{#if acct.mode === 'asking' && acct.offer}
		{@const theirs = compared?.offered ?? { count: acct.offer.talkgroups.length, priority: acct.offer.talkgroups.filter((e) => e.priority).length }}
		{@const ours = compared?.current ?? { count: listening.saved.length, priority: listening.saved.filter((e) => e.priority).length }}
		<section class="panel" aria-labelledby="account-offer-heading">
			<h2 id="account-offer-heading">Use the listening set saved to your account?</h2>
			<p>
				Your account has {holds(theirs, acct.offer.basket?.calls.length ?? 0)}. This browser has {holds(ours, basket.basket.calls.length)}. Nothing is merged: choose one.
			</p>
			<div class="actions">
				<button type="button" onclick={() => acct.useAccounts()}>Use my account's set</button>
				<button type="button" class="secondary" onclick={() => acct.keepBrowsers()}>Keep this browser's set</button>
			</div>
			{#if compared}<SetDifferences c={compared} offered="your account" current="this browser" />{/if}
			<p class="hint">Keeping this browser's set saves it to your account in place of the one there. The look, playback settings and basket go with the set.</p>
		</section>
	{/if}
{/snippet}

{#snippet notes()}
	{#if notice === 'signin-failed'}
		<p class="alert" role="alert">Couldn't sign you in. Try again from the account menu. Listening works as before.</p>
	{:else if notice === 'signin-disabled'}
		<p class="alert" role="alert">This account has been turned off here, so you weren't signed in. Listening works as before.</p>
	{:else if notice === 'signin-not-pagerarchive'}
		<p class="alert" role="alert">RadioArchive here is for PagerArchive's users. Listening works as before.</p>
	{:else if notice === 'signin-unavailable'}
		<p class="alert" role="alert">Signing in isn't available right now. Listening works as before.</p>
	{:else if notice === 'signed-out'}
		<p class="ok" role="status">You're signed out. This browser keeps its listening set.</p>
	{:else if notice === 'signed-out-here'}
		<p class="alert" role="status">You're signed out of the radio, but the sign-in service couldn't be reached to sign you out there too.</p>
	{/if}

	{#if acct.clearing === 'confirm'}
		<section class="panel" aria-labelledby="account-clear-heading">
			<h2 id="account-clear-heading">Clear what your account holds?</h2>
			<p>Your listening set, priority marks, playback settings, look and download basket are removed from your account. This browser keeps its own.</p>
			<div class="actions">
				<button type="button" class="danger" onclick={() => acct.clear()}>Clear my account's settings</button>
				<button type="button" class="secondary" onclick={() => (acct.clearing = '')}>Cancel</button>
			</div>
		</section>
	{:else if acct.clearing === 'cleared'}
		<p class="ok" role="status">Your account holds nothing now. This browser keeps its listening set; a change you make while signed in is saved to your account again.</p>
	{:else if acct.clearing === 'failed'}
		<p class="alert" role="alert">Couldn't clear your account just now. Try again in a minute.</p>
	{/if}
{/snippet}

<Frame dockLabel="Player" {otherApp}>
	{#snippet menu()}<Menu {brand} current={page.url.pathname} {top} {groups} open={opened} ontoggle={(id, was) => (opened = { ...opened, [id]: !was })} />{/snippet}
	{#snippet start()}<a class="brand" href="/">RadioArchive</a>{/snippet}
	{#snippet dock()}<Dock {player} {avoid} {resume} />{/snippet}
	{#snippet notices()}
		<!-- The live feed's notices (R15, R81), above the dock, while they're
		     on, each announced once as it comes. The recorder notice can be put
		     away, and goes by itself after 10 s (ADR 0050); the refused
		     socket's stay while the feed tries again, since nothing plays
		     until it gets in. -->
		<div class="notice-place" role="status" aria-atomic="false" bind:offsetHeight={noticeRoom}>
			{#if player.notices.recorders && !dismissal.dismissed}<TimedNotice text="Some talkgroups aren't being received right now." ondismiss={() => dismissal.dismiss()} />{/if}
			<!-- A refused socket (R71; ADR 0037, 0039): the feed tries again by itself. -->
			{#if player.notices.radio_full}<p class="feed-notice limit">The radio is full right now. Trying again…</p>{/if}
			{#if player.notices.too_many_live}<p class="feed-notice limit">{tryingAgain(player.liveLimit)}</p>{/if}
			<!-- Avoid's toast (ADR 0055), a fresh one for each press. -->
			{#if avoid.toast}{#key avoid.toast.n}<AvoidToast name={avoid.toast.name} onundo={() => avoid.undo()} ondismiss={() => avoid.dismiss()} />{/key}{/if}
		</div>
	{/snippet}
	{#snippet account()}
		<AccountMenu account={who} bind:theme bind:look onlook={chooseLook} ontheme={chooseTheme} signIn={signInHref} onsignout={() => acct.signOut()}>
			{#snippet extra({ close }: { close: () => void })}
				<!-- Playback settings (R48), with the look (R82), signed in or out. -->
				<label class="setting">
					<input type="checkbox" checked={alerts} onchange={(e) => chooseAlerts(e.currentTarget.checked)} />
					<span>Alert sounds<span class="setting-hint">A talkgroup's sound when a call starts on it</span></span>
				</label>
				{#if acct.who}
					<p class="saved" role="status">
						{#if acct.mode === 'saving'}
							{acct.saveFailed ? "Couldn't save to your account. It tries again at your next change." : 'Your listening set, basket and settings are saved to your account.'}
						{:else if acct.mode === 'asking'}
							Choose which listening set to keep.
						{:else if acct.mode === 'not-saved'}
							This account's settings aren't saved here.
						{:else if acct.mode === 'unavailable'}
							Couldn't reach your account just now.
						{/if}
					</p>
					{#if acct.mode === 'saving'}
						<button type="button" class="ghost clear" onclick={() => (close(), (acct.clearing = 'confirm'))}>Clear saved settings</button>
					{/if}
					<!-- The listener's alias requests (R134; ADR 0077). -->
					<a class="button ghost requests" href="/requests" onclick={() => close()}>My requests</a>
					{#if acct.passkeys}
						<!-- R137 (ADR 0079): beside PagerArchive, the shared sign-in's
						     optional passkeys, added and removed on Authentik's own
						     pages, worded as PagerArchive's Profile. Adding one comes
						     back to this page. -->
						<section class="passkeys" aria-labelledby="passkeys-heading">
							<h2 id="passkeys-heading">Passkeys</h2>
							<p class="help">
								Sign in with your fingerprint, face, phone or security key instead of typing your password. It's optional: your password keeps working, and "Forgot password" still gets you back in if you lose a passkey.
							</p>
							<a class="button ghost menu-link" href={passkeyAddFrom(acct.passkeys.add, page.url.href)}>Add a passkey</a>
							<a class="button ghost menu-link" href={acct.passkeys.manage}>See or remove your passkeys</a>
							<p class="help">On the sign-in page, choose the email field: your browser offers your passkey there.</p>
						</section>
					{/if}
				{/if}
			{/snippet}
		</AccountMenu>
	{/snippet}
	{#snippet tools()}
		{#if screened}
			<!-- With no bottom bar on the two screens, the basket and, for an
			     admin, the admin pages are a tap away in the top bar. -->
			<a class="button ghost icon-button top-link" href="/basket" aria-label="Basket{held ? `, ${held} ${held === 1 ? 'call' : 'calls'}` : ''}" title="Basket"
				><Icon svg={dockIcons.basket} />{#if held}<span class="count" aria-hidden="true">{held}</span>{/if}</a
			>
			{#if groups.length}<a class="button ghost icon-button top-link" href={groups[0].href} aria-label="Admin" title="Admin"><Icon name="shield" /></a>{/if}
		{/if}
	{/snippet}
	{#snippet bottomBar()}{#if !screened}<BottomBar entries={bar} {groups} current={page.url.pathname} />{/if}{/snippet}

	{#if screened}
		<!-- The home-screen app's two screens (R129; ADR 0075). What's
		     playing is at the top of each: the whole display on Live, the slim
		     line on Recent calls while listening, as on the site's pages. -->
		{#snippet messages()}{@render prompts()}{@render notes()}{/snippet}
		{#snippet live()}<NowPlaying {player} inScreen />{#if !checking}<ListenPage />{/if}{/snippet}
		{#snippet recent()}{#if player.phase !== 'stopped'}<NowPlaying {player} variant="slim" inScreen />{/if}{#if !checking}<RecentPage at={recentAt} />{/if}{/snippet}
		<Screens current={screen} onselect={choose} {messages} {live} {recent} room={noticeRoom} />
	{:else}
		{@render prompts()}

		<!-- In Safari on an iPhone or iPad, not from the home screen: how to add
		     it there, until dismissed (R127; ADR 0071). -->
		<InstallHint />

		<!-- Now playing at the top (R45, R113; ADR 0051): the whole display on the
		     Listen page, idle too when not listening; a slim line on the others
		     while listening. The dock holds the controls. -->
		{#if page.url.pathname === '/'}
			<NowPlaying {player} />
		{:else if player.phase !== 'stopped'}
			<NowPlaying {player} variant="slim" />
		{/if}

		{@render notes()}

		{#if !checking}{@render children()}{/if}
		<!-- Room at the page's foot for the feed's notices while one is shown,
		     so the end of the page can always be scrolled out from under it. -->
		{#if noticeRoom}<div class="notice-room" aria-hidden="true" style:height="{noticeRoom}px"></div>{/if}
	{/if}
</Frame>

<style>
	/* The side menu carries the brand on desktops; phones have none, so the
	   top bar does. */
	.brand {
		display: none;
		color: var(--fg);
		font-size: var(--text-lg);
		font-weight: var(--weight-heavy);
		text-decoration: none;
	}
	@media (max-width: 47.99rem) {
		.brand {
			display: inline;
		}
	}
	/* As the menu's own rows. */
	.setting {
		display: flex;
		align-items: flex-start;
		gap: var(--space-sm);
		min-height: var(--target);
		padding: var(--space-xs) var(--space-md);
		font-size: var(--text-sm);
		cursor: pointer;
	}
	.setting-hint {
		display: block;
		color: var(--muted);
	}
	/* A feed notice: a notice's look (ArchiveUx section 4), placed by
	   .notice-place. It stays while it's on, so it has no timing. */
	.feed-notice {
		margin: 0;
		padding: var(--space-sm) var(--space-md);
		background: var(--highlight);
		color: var(--fg);
		border: var(--border-width-strong) solid var(--notice-edge);
		border-radius: var(--radius);
		box-shadow: var(--notice-shadow);
		font-size: var(--text-sm);
	}
	/* The notice place sits --space-lg above the dock (--space-sm on
	   phones); the room keeps that gap too. */
	.notice-room {
		flex: none;
		margin-top: var(--space-lg);
	}
	.saved {
		margin: 0;
		padding: var(--space-xs) var(--space-md);
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.saved:empty {
		display: none;
	}
	/* As the menu's own rows. */
	.clear,
	.requests,
	.menu-link {
		justify-content: flex-start;
		width: 100%;
		padding: 0 var(--space-md);
		font-weight: var(--weight-normal);
	}
	/* The account menu's passkeys (R137): a heading and help as the menu's
	   own small text, the links as its rows. The help wraps to the menu's
	   width and never widens it. */
	.passkeys {
		display: flex;
		flex-direction: column;
		gap: var(--space-2xs);
		margin-top: var(--space-2xs);
		padding-top: var(--space-xs);
		border-top: var(--border-width) solid var(--border);
	}
	.passkeys h2 {
		margin: 0;
		padding: 0 var(--space-md);
		font-size: var(--text-sm);
		font-weight: var(--weight-strong);
	}
	.passkeys .help {
		width: 0;
		min-width: 100%;
		margin: 0;
		padding: 0 var(--space-md);
		box-sizing: border-box;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.alert {
		margin: 0 0 var(--space-md);
		padding: var(--space-sm) var(--space-md);
		background: var(--warn-bg);
		color: var(--warn-fg);
		border-radius: var(--radius);
	}
	.ok {
		margin: 0 0 var(--space-md);
	}
	.panel {
		margin: 0 0 var(--space-xl);
		padding: var(--space-lg);
		background: var(--surface);
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius);
	}
	.panel h2 {
		margin-top: 0;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-sm);
	}
	.hint {
		margin-bottom: 0;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	/* The basket and admin links in the top bar on the two screens: icons,
	   the basket's count on its corner. */
	.top-link {
		position: relative;
	}
	.top-link .count {
		position: absolute;
		top: var(--space-3xs);
		right: var(--space-3xs);
		padding: 0 var(--space-2xs);
		border-radius: var(--radius-badge);
		background: var(--accent);
		color: var(--accent-fg);
		font-size: var(--text-xxs);
		line-height: var(--leading-tight);
		font-variant-numeric: tabular-nums;
	}

	/* The home-screen app (R129; ADR 0075): app.html marks the root
	   data-standalone from the home screen only, so a browser tab never
	   matches any of this. No grey flash on a tap, no rubber band at the
	   page's ends, and controls are pressed, never selected as text; what
	   they're about (a call's details, the lists) stays selectable. */
	:global(:root[data-standalone]) {
		-webkit-tap-highlight-color: transparent;
		overscroll-behavior: none;
	}
	:global(:root[data-standalone] body) {
		overscroll-behavior: none;
	}
	:global(:root[data-standalone] :is(button, .button, [role='tab'], nav a, .frame > .top a)) {
		-webkit-user-select: none;
		user-select: none;
		-webkit-touch-callout: none;
	}
	/* The notch, the Dynamic Island and the home indicator: with
	   viewport-fit=cover the page reaches the screen's edges, so the top
	   bar and the page keep out of the safe-area insets (landscape's sides;
	   the status bar's, if iOS ever draws the page under it). */
	@media (max-width: 47.99rem) {
		:global(:root[data-standalone] .frame > .top) {
			padding-top: max(var(--space-sm), env(safe-area-inset-top));
			padding-right: max(var(--page-pad-phone), env(safe-area-inset-right));
			padding-left: max(var(--page-pad-phone), env(safe-area-inset-left));
		}
		:global(:root[data-standalone] .frame > main) {
			padding-right: max(var(--page-pad-phone), env(safe-area-inset-right));
			padding-left: max(var(--page-pad-phone), env(safe-area-inset-left));
		}
		/* The two screens: no bottom bar, so the dock is at the screen's foot,
		   its surface reaching under the home indicator, and the notices
		   just above it. The page doesn't scroll; each screen does. */
		:global(:root[data-screens]),
		:global(:root[data-screens] body) {
			overflow: hidden;
		}
		:global(:root[data-screens] .frame) {
			padding-bottom: 0;
		}
		:global(:root[data-screens] .frame > .dock) {
			bottom: 0;
			padding-right: max(var(--page-pad-phone), env(safe-area-inset-right));
			padding-bottom: calc(var(--space-sm) + env(safe-area-inset-bottom));
			padding-left: max(var(--page-pad-phone), env(safe-area-inset-left));
		}
		:global(:root[data-screens] .notice-place) {
			bottom: calc(var(--dock-offset) + var(--space-sm));
		}
	}
</style>
