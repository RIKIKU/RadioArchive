<script lang="ts">
	// "Reception in Grafana" (SPEC.md R128; ADR 0073): an admin's link from
	// an ended call to its reception record in the monitoring stack's Loki,
	// which says how well the recorder decoded it. Only for an admin, and
	// only where the deployment names its Grafana (GRAFANA_URL); listeners
	// see nothing. A call older than the logs' retention opens Explore and
	// finds nothing, which is all right.
	import { useAccount } from '#lib/account/context.ts';
	import { grafana, receptionURL, type Grafana } from './reception.ts';

	interface Props {
		callId: string;
		startedAt: string;
		durationMs: number;
	}
	let { callId, startedAt, durationMs }: Props = $props();

	const account = useAccount();
	let g: Grafana | null = $state(null);
	$effect(() => {
		if (!account?.who?.admin) return;
		let current = true;
		void grafana().then((next) => {
			if (current) g = next;
		});
		return () => {
			current = false;
		};
	});
	const href = $derived(g ? receptionURL(g, callId, startedAt, durationMs) : '');
</script>

{#if account?.who?.admin && href}
	<p class="reception"><a {href} target="_blank" rel="noopener noreferrer">Reception in Grafana</a></p>
{/if}

<style>
	.reception {
		margin: var(--space-md) 0 0;
		font-size: var(--text-sm);
	}
</style>
