<script lang="ts">
	// The install hint (SPEC.md R127; ADR 0071): in Safari on an iPhone or
	// iPad, and only in a tab, never from the home screen nor on any other
	// platform, one line says how to add the radio to the Home Screen. It
	// stays until it's dismissed, and once dismissed it never comes back in
	// this browser. ArchiveUx's info banner, compact, with a close button:
	// no modal, nothing that moves or asks again.
	import { Icon } from 'archiveux/components';
	import { hintWanted, dismissHint } from './hint.ts';
	import { whereNow } from './platform.ts';

	const text = 'Add RadioArchive to your Home Screen: Share → Add to Home Screen';
	let shown = $state(hintWanted(whereNow()));

	function dismiss() {
		shown = false;
		dismissHint();
	}
</script>

{#if shown}
	<div class="banner install-hint" data-tone="info" data-install-hint>
		<Icon name="info" />
		<p>{text}</p>
		<button type="button" class="ghost icon-button" aria-label="Dismiss: {text}" onclick={dismiss}><Icon name="close" /></button>
	</div>
{/if}

<style>
	/* One line beside its close button; the banner's own padding, a little
	   less at the end where the button's target makes its own room. */
	.install-hint {
		align-items: center;
		padding-block: var(--space-3xs);
		padding-inline-end: var(--space-3xs);
		font-size: var(--text-sm);
	}
	.install-hint > :global(.ui-icon) {
		margin-top: 0;
	}
	p {
		flex: 1 1 auto;
		min-width: 0;
	}
	.icon-button {
		flex: none;
		min-height: var(--target);
		color: inherit;
	}
</style>
