<script lang="ts">
	// A call's units, each by its alias, else its radio ID (R27), each a link
	// to the radio's page (R131; ADR 0077), where a signed-in listener can
	// suggest an alias for a bare radio ID, or a better one.
	import { unitHref } from './requests.ts';

	let { units, system }: { units: { id: number; name: string; named: boolean }[]; system?: number } = $props();
</script>

{#each units as u, i (u.id)}{#if i > 0}{', '}{/if}<a
		class="unit"
		href={unitHref(u.id, system)}
		data-bare={u.named ? undefined : 'yes'}
		title={u.named ? undefined : 'No alias yet: suggest one'}>{u.name}</a
	>{/each}

<style>
	.unit {
		color: inherit;
		text-decoration: underline;
	}
	.unit[data-bare] {
		text-decoration-style: dotted;
	}
</style>
