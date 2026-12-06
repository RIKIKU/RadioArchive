<script lang="ts">
	// The home-screen app's two screens on a phone (SPEC.md R129; ADR 0075),
	// as the Android app has them: a tab row under the top bar, Live and
	// Recent calls, and the two screens side by side under it, one at a time
	// in view. A swipe moves between them (the pager scrolls sideways and
	// snaps to a screen); the tabs do the same without one, for VoiceOver,
	// a keyboard or one hand. The dock stays at the foot of both, outside
	// the pager, so nothing at the foot moves during a swipe.
	//
	// - The tabs are the ARIA tabs pattern: a tablist of two tabs, each
	//   controlling its screen's tabpanel. The arrows, Home and End move
	//   between them and choose as they go; only the chosen tab is in the
	//   Tab order.
	// - The screen out of view is inert: not focusable, not read out, not
	//   pressed, though it's drawn while a swipe brings it in.
	// - Each screen scrolls on its own and keeps its place: a swipe to Live
	//   and back finds Recent calls where it was.
	// - Which screen is chosen is the page's address (the layout's): a swipe
	//   or a tab asks the layout (onselect), and the pager follows the
	//   address, so Back works as it does on the site.
	// - messages: what the layout says about the account or a sign-in, above
	//   the tabs, as it's about both screens.
	import { tick, type Snippet } from 'svelte';
	import { offsetOf, restingOn, screenNames, screens, tabFor, type Screen } from './screens.ts';

	let {
		current,
		onselect,
		messages,
		live,
		recent,
		room = 0
	}: {
		current: Screen;
		onselect: (s: Screen) => void;
		messages?: Snippet;
		live: Snippet;
		recent: Snippet;
		/** How tall the feed's notices are, kept free at each screen's foot. */
		room?: number;
	} = $props();

	const panels: Record<Screen, Snippet> = $derived({ live, recent });
	const tabs: Record<Screen, HTMLButtonElement | undefined> = $state({ live: undefined, recent: undefined });
	let pager: HTMLDivElement | undefined = $state();

	// The document's title names the screen, as each page's own would: after
	// theirs, as both pages are drawn and each sets its own.
	$effect(() => {
		const title = `${screenNames[current]} · RadioArchive`;
		document.title = title;
		void tick().then(() => (document.title = title));
	});

	const still = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

	// The pager follows the chosen screen: at once when the screens first
	// show or the window changes size, smoothly after a tab or Back.
	// While the pager is being steered there, its scrolling isn't a swipe:
	// nothing is chosen until it arrives, or the listener takes over.
	let placed = false;
	let steering: number | undefined;
	$effect(() => {
		const el = pager;
		const s = current;
		if (!el) return;
		clearTimeout(settling);
		const left = offsetOf(s, el.clientWidth);
		if (Math.abs(el.scrollLeft - left) < 1) {
			placed = true;
			steering = undefined;
			return;
		}
		steering = left;
		el.scrollTo({ left, behavior: placed && !still() ? 'smooth' : 'instant' });
		placed = true;
	});
	$effect(() => {
		const el = pager;
		if (!el) return;
		const takeOver = () => (steering = undefined);
		const how = { passive: true };
		for (const e of ['touchstart', 'pointerdown', 'wheel']) el.addEventListener(e, takeOver, how);
		return () => {
			for (const e of ['touchstart', 'pointerdown', 'wheel']) el.removeEventListener(e, takeOver);
		};
	});
	$effect(() => {
		const el = pager;
		if (!el) return;
		const fit = () => el.scrollTo({ left: offsetOf(current, el.clientWidth), behavior: 'instant' });
		addEventListener('resize', fit);
		return () => removeEventListener('resize', fit);
	});

	// A swipe has come to rest when the pager stops scrolling: the screen
	// most in view is chosen. Safari has no scrollend before 26, so a short
	// quiet spell after the last scroll stands in for it.
	let settling: ReturnType<typeof setTimeout> | undefined;
	function scrolled() {
		clearTimeout(settling);
		settling = setTimeout(rest, 120);
	}
	function rest() {
		const el = pager;
		if (!el) return;
		if (steering !== undefined) {
			if (Math.abs(el.scrollLeft - steering) < 2) steering = undefined;
			return;
		}
		const s = restingOn(el.scrollLeft, el.clientWidth);
		if (s !== current) onselect(s);
	}
	$effect(() => () => clearTimeout(settling));

	function keydown(e: KeyboardEvent, from: Screen) {
		const to = tabFor(e.key, from);
		if (!to) return;
		e.preventDefault();
		tabs[to]?.focus();
		onselect(to);
	}
</script>

<div class="screens" data-screens-current={current}>
	{#if messages}<div class="messages">{@render messages()}</div>{/if}
	<div class="tabs" role="tablist" aria-label="Screens">
		{#each screens as s (s)}
			<button
				type="button"
				class="ghost tab"
				role="tab"
				id="screen-tab-{s}"
				aria-controls="screen-{s}"
				aria-selected={s === current}
				tabindex={s === current ? 0 : -1}
				bind:this={tabs[s]}
				onclick={() => onselect(s)}
				onkeydown={(e) => keydown(e, s)}>{screenNames[s]}</button
			>
		{/each}
	</div>
	<div class="pager" bind:this={pager} onscroll={scrolled}>
		{#each screens as s (s)}
			<div class="screen" role="tabpanel" id="screen-{s}" aria-labelledby="screen-tab-{s}" data-screen={s} inert={s !== current} aria-hidden={s !== current ? true : undefined}>
				{@render panels[s]()}
				<!-- Room at the foot for the feed's notices while one shows. -->
				{#if room}<div class="room" aria-hidden="true" style:height="{room}px"></div>{/if}
			</div>
		{/each}
	</div>
</div>

<style>
	/* Between the top bar and the dock, filling the width: the page itself
	   never scrolls; each screen does. */
	.screens {
		position: fixed;
		top: var(--topbar-height, 0);
		bottom: var(--dock-offset);
		left: 0;
		right: 0;
		display: flex;
		flex-direction: column;
		background: var(--bg);
	}
	.messages {
		flex: none;
		max-height: 50%;
		overflow-y: auto;
		overscroll-behavior: contain;
		padding: var(--space-sm) max(var(--page-pad-phone), env(safe-area-inset-right)) 0 max(var(--page-pad-phone), env(safe-area-inset-left));
	}
	.tabs {
		display: flex;
		flex: none;
		padding: 0 env(safe-area-inset-right) 0 env(safe-area-inset-left);
		border-bottom: var(--border-width) solid var(--border);
	}
	/* Two halves of the row; the chosen one in the page's colour, weighted,
	   with the accent under it, the other muted (both AA on --bg). */
	.tab {
		flex: 1 1 0;
		min-width: 0;
		border-radius: 0;
		color: var(--muted);
		font-weight: var(--weight-normal);
	}
	.tab[aria-selected='true'] {
		color: var(--fg);
		font-weight: var(--weight-strong);
		box-shadow: inset 0 calc(-1 * var(--border-width-strong)) 0 var(--accent);
	}
	.tab:focus-visible {
		outline-offset: calc(-1 * var(--focus-width));
	}
	/* The two screens side by side, one in view, a swipe snapping to each. */
	.pager {
		display: flex;
		flex: 1 1 auto;
		min-height: 0;
		overflow-x: auto;
		overflow-y: hidden;
		overscroll-behavior-x: contain;
		scroll-snap-type: x mandatory;
		scrollbar-width: none;
	}
	.pager::-webkit-scrollbar {
		display: none;
	}
	.screen {
		flex: 0 0 100%;
		min-width: 0;
		overflow-y: auto;
		overscroll-behavior-y: contain;
		scroll-snap-align: start;
		scroll-snap-stop: always;
		padding: var(--page-pad-phone) max(var(--page-pad-phone), env(safe-area-inset-right)) var(--page-pad-phone) max(var(--page-pad-phone), env(safe-area-inset-left));
	}
	/* The tab names the screen; its page's heading stays for screen readers. */
	.screen :global(h1) {
		position: absolute;
		width: var(--hidden-size);
		height: var(--hidden-size);
		padding: 0;
		margin: calc(-1 * var(--hidden-size));
		overflow: hidden;
		clip: rect(0, 0, 0, 0);
		white-space: nowrap;
		border: 0;
	}
	.room {
		flex: none;
		margin-top: var(--space-lg);
	}
	/* The tabs are controls: pressed, never selected as text. */
	.tabs {
		-webkit-user-select: none;
		user-select: none;
		-webkit-touch-callout: none;
	}
</style>
