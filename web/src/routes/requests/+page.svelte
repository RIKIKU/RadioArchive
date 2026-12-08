<script lang="ts">
	// My requests (SPEC.md R134; issue #205, ADR 0077), as PagerArchive's M6
	// has them: the signed-in listener's alias requests, waiting and closed,
	// each with its status and any feedback, with Edit and Withdraw while it
	// waits. A request starts on a radio's page: press a unit where it's
	// heard.
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { useAccount } from '#lib/account/context.ts';
	import { deploymentZone } from '#lib/admin/api.ts';
	import RequestCard from '#lib/requests/RequestCard.svelte';
	import RequestForm from '#lib/requests/RequestForm.svelte';
	import { myRequests, refusalText, withdrawRequest, type AliasRequest } from '#lib/requests/requests.ts';

	const acct = useAccount();
	let requests: AliasRequest[] | undefined = $state();
	let phase: 'loading' | 'shown' | 'sign-in' | 'failed' = $state('loading');
	let timeZone = $state('UTC');
	let editing: number | undefined = $state();
	let confirming: number | undefined = $state();
	let notice = $state('');
	let error = $state('');
	let several = $state(false);

	const waiting = $derived(requests?.filter((r) => r.status === 'waiting') ?? []);
	const closed = $derived(requests?.filter((r) => r.status !== 'waiting') ?? []);
	const signIn = $derived(`/auth/signin?return=${encodeURIComponent(page.url.pathname)}`);

	async function load() {
		const a = await myRequests();
		if (a.status === 200 && a.body) {
			requests = a.body.requests;
			phase = 'shown';
		} else phase = a.status === 401 ? 'sign-in' : 'failed';
	}

	onMount(() => {
		void deploymentZone().then((z) => (timeZone = z));
		void fetch('/api/v1/catalogue', { headers: { Accept: 'application/json' } })
			.then((r) => (r.ok ? r.json() : undefined))
			.then((c: { systems?: unknown[] } | undefined) => (several = !!c?.systems?.length))
			.catch(() => {});
		void load();
	});
	// Signing in elsewhere in the frame reads them again.
	$effect(() => {
		if (acct?.who && phase === 'sign-in') void load();
	});

	function done(message: string) {
		editing = undefined;
		notice = message;
		void load();
	}

	async function withdraw(r: AliasRequest) {
		error = notice = '';
		const a = await withdrawRequest(r.id);
		confirming = undefined;
		if (a.status >= 200 && a.status < 300) notice = 'Request withdrawn.';
		else error = refusalText(a);
		void load();
	}
</script>

<svelte:head><title>My requests · RadioArchive</title></svelte:head>

<h1>My requests</h1>
{#if phase === 'sign-in'}
	<p>Sign in to see your requests.</p>
	<p><a class="button" href={signIn}>Sign in</a></p>
{:else if phase === 'failed'}
	<p class="error" role="alert">Couldn't reach the server just now. Try again in a minute.</p>
{:else}
	<p class="status">
		Suggest an alias for a radio, a better alias, or its deletion: press a unit where it's heard, on the Listen page, in
		Recent calls or on a call's page. An admin reviews each request. You can edit or withdraw a request while it waits.
	</p>
	<div aria-live="polite">{#if notice}<p class="ok" role="status">{notice}</p>{/if}</div>
	{#if error}<p class="error" role="alert">{error}</p>{/if}

	<h2>Waiting</h2>
	{#if phase === 'loading'}<p class="status" role="status">Loading…</p>{:else if waiting.length === 0}<p class="status">None.</p>{/if}
	{#each waiting as r (r.id)}
		{#if editing === r.id}
			<RequestForm kind={r.kind} system={r.system.id} unit={r.unit} existing={r} onDone={done} onCancel={() => (editing = undefined)} />
		{:else}
			<RequestCard {r} {timeZone} {several} level={3}>
				{#snippet actions()}
					{#if confirming === r.id}
						<span>Withdraw this request?</span>
						<button type="button" class="danger" onclick={() => withdraw(r)}>Withdraw</button>
						<button type="button" class="secondary" onclick={() => (confirming = undefined)}>Don't</button>
					{:else}
						<button type="button" class="secondary" onclick={() => ((editing = r.id), (notice = ''))} aria-label="Edit: request for {r.unit}">Edit</button>
						<button type="button" class="secondary" onclick={() => (confirming = r.id)} aria-label="Withdraw: request for {r.unit}">Withdraw</button>
					{/if}
				{/snippet}
			</RequestCard>
		{/if}
	{/each}

	<h2>Closed</h2>
	{#if phase === 'shown' && closed.length === 0}<p class="status">None yet.</p>{/if}
	<div data-testid="closed-requests">
		{#each closed as r (r.id)}<RequestCard {r} {timeZone} {several} level={3} />{/each}
	</div>
{/if}

<style>
	h2 {
		font-size: var(--text-lg);
		margin: var(--space-xl) 0 var(--space-2xs);
	}
	.status {
		color: var(--muted);
		max-width: var(--measure);
	}
</style>
