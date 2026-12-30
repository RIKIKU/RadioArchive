<script lang="ts">
	// Play on a speaker (SPEC.md R142; ADR 0081), on the Listen page: one
	// button that opens what this browser can do with the listening set's
	// stream. Safari's own audio controls, with their AirPlay button; Cast
	// in Chrome and Edge; and Copy stream link, everywhere, for a speaker's
	// own app. Starting it here stops live listening in the page, which
	// would be heard twice.
	import { onMount, tick } from 'svelte';
	import { Icon } from 'archiveux/components';
	import { usePlayer } from '#lib/audio/context.ts';
	import { copyText } from '#lib/share/link.ts';
	import { MAX_LINK, cast, senderOf, showIn, speakerAudio, stopStream, type Sender } from './speaker.ts';

	let {
		link
	}: {
		/** The set's stream, '' while the set is empty. */
		link: string;
	} = $props();

	const player = usePlayer();
	const icon =
		'<path d="M5 5a2 2 0 0 1 2 -2h10a2 2 0 0 1 2 2v14a2 2 0 0 1 -2 2h-10a2 2 0 0 1 -2 -2z" /><path d="M9 14a3 3 0 1 0 6 0a3 3 0 1 0 -6 0" /><path d="M12 7l0 .01" />';

	let open = $state(false);
	let sender: Sender = $state();
	let playing = $state(false);
	let casting = $state(false);
	let pausedAt = 0;
	let said = $state('');
	let byHand = $state(false);
	let field: HTMLInputElement | undefined = $state();
	const tooLong = $derived(link.length > MAX_LINK);

	onMount(() => {
		sender = senderOf(window, HTMLMediaElement.prototype);
		const a = speakerAudio();
		playing = !a.paused;
		if (playing) open = true;
		const started = () => {
			playing = true;
			said = '';
			player.stop();
		};
		const stopped = () => {
			if (playing) pausedAt = Date.now();
			playing = false;
		};
		const failed = () => {
			// Letting go of the stream ends in an error too, with no source.
			if (!a.hasAttribute('src') || casting) return;
			playing = false;
			said = "Couldn't play the stream. Try again in a minute.";
		};
		// The speaker let go, or another app took it: not here instead.
		const left = () => {
			if (sender === 'cast') stopStream();
		};
		a.addEventListener('play', started);
		a.addEventListener('pause', stopped);
		a.addEventListener('ended', stopped);
		// Letting go of it drops the pause event, but not this one.
		a.addEventListener('emptied', stopped);
		a.addEventListener('error', failed);
		a.remote?.addEventListener?.('disconnect', left);
		return () => {
			a.removeEventListener('play', started);
			a.removeEventListener('pause', stopped);
			a.removeEventListener('ended', stopped);
			a.removeEventListener('emptied', stopped);
			a.removeEventListener('error', failed);
			a.remote?.removeEventListener?.('disconnect', left);
		};
	});

	// Safari's controls play the set as it is when they're pressed: what's
	// playing already isn't changed under the listener. A few seconds after a
	// pause (choosing a speaker may pause it for a moment) the stream is let
	// go, so the next play is live rather than where it stopped.
	$effect(() => {
		if (sender !== 'airplay' || !open || playing || !link || tooLong) return;
		const url = link;
		const ready = setTimeout(() => (speakerAudio().src = url), Math.max(0, pausedAt + 3000 - Date.now()));
		return () => clearTimeout(ready);
	});

	async function pickCast() {
		said = '';
		casting = true;
		const why = await cast(link);
		casting = false;
		if (why === 'none') said = 'No Cast speakers found on this network.';
		else if (why === 'failed') said = "Couldn't cast to a speaker. Try again in a minute.";
	}

	async function copy() {
		byHand = false;
		if (await copyText(link)) {
			said = 'Stream link copied.';
			return;
		}
		said = '';
		byHand = true;
		await tick();
		field?.focus();
		field?.select();
	}
</script>

<div class="speaker">
	<button type="button" class="secondary" aria-expanded={open} aria-controls="speaker-panel" onclick={() => (open = !open)}>
		<Icon svg={icon} />Play on a speaker
	</button>
	<!-- Kept while it's closed, so a speaker plays on. -->
	<div class="panel" id="speaker-panel" hidden={!open}>
		{#if !link && !playing}
			<p class="hint">Switch on some talkgroups first.</p>
		{:else if tooLong && !playing}
			<p class="hint">This set is too long for a stream link. Switch some talkgroups off to play it on a speaker.</p>
		{:else}
			{#if sender === 'airplay'}
				<div class="controls" {@attach showIn}></div>
				<p class="hint">Press play, then the AirPlay button to choose a speaker.</p>
			{/if}
			<div class="actions">
				{#if sender === 'cast'}
					{#if playing}
						<button type="button" onclick={stopStream}>Stop casting</button>
					{:else}
						<button type="button" disabled={casting} onclick={pickCast}>Cast…</button>
					{/if}
				{/if}
				{#if link && !tooLong}<button type="button" class="secondary" onclick={copy}>Copy stream link</button>{/if}
			</div>
			{#if byHand}
				<label class="by-hand">
					<span>Copy this link</span>
					<input bind:this={field} type="text" readonly value={link} onfocus={(e) => e.currentTarget.select()} />
				</label>
			{/if}
			<p class="hint">Plays your listening set as it is now, some seconds behind live. Paste the link into a speaker's or media player's own app.</p>
		{/if}
		<p class="said" role="status">{said}</p>
	</div>
</div>

<style>
	.speaker {
		margin-bottom: var(--space-md);
	}
	.speaker > button {
		gap: var(--space-xs);
	}
	.panel {
		margin-top: var(--space-sm);
		padding: var(--space-md);
		max-width: var(--field-search);
		background: var(--surface);
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius);
	}
	.panel[hidden] {
		display: none;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-sm);
	}
	.controls {
		margin-bottom: var(--space-xs);
	}
	.controls :global(audio) {
		display: block;
		width: 100%;
	}
	.hint,
	.said {
		margin: var(--space-sm) 0 0;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.controls + .hint {
		margin: 0 0 var(--space-sm);
	}
	.hint:first-child {
		margin-top: 0;
	}
	.said {
		color: var(--fg);
	}
	.said:empty {
		display: none;
	}
	.by-hand {
		display: grid;
		gap: var(--space-2xs);
		margin-top: var(--space-sm);
		font-size: var(--text-sm);
	}
	.by-hand input {
		min-width: 0;
		width: 100%;
	}
</style>
