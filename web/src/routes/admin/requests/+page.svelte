<script lang="ts">
	// Alias requests (SPEC.md R135; issue #205, ADR 0077), an admin page, as
	// PagerArchive's M6 review is: the waiting requests, oldest first, each
	// with the radio's alias now beside the one asked for. Approve applies a
	// request exactly as it was made (audited, R54); Reject needs feedback
	// for the person who asked. Admins can't edit a request. A second tab
	// lists the last 100 closed.
	import { onMount } from 'svelte';
	import AdminPage from '#lib/admin/AdminPage.svelte';
	import { admin, deploymentZone, type Access, type AdminError } from '#lib/admin/api.ts';
	import { refreshWaiting } from '#lib/requests/waiting.svelte.ts';
	import RequestCard from '#lib/requests/RequestCard.svelte';
	import { MAX_TEXT, type AliasRequest } from '#lib/requests/requests.ts';

	let access: Access = $state('checking');
	let tab: 'waiting' | 'closed' = $state('waiting');
	let requests: AliasRequest[] | undefined = $state();
	let timeZone = $state('UTC');
	let several = $state(false);
	let error = $state('');
	let notice = $state('');
	let rejecting: number | undefined = $state();
	let feedback = $state('');
	let feedbackError = $state('');
	let busy = $state(false);

	async function load() {
		const a = await admin<{ requests: AliasRequest[] }>('GET', `/alias-requests?status=${tab}`);
		access = a.access;
		if (a.access === 'open' && a.body) requests = a.body.requests;
	}

	onMount(() => {
		void deploymentZone().then((z) => (timeZone = z));
		void admin<{ id: number }[]>('GET', '/systems').then((s) => (several = (s.body?.length ?? 0) > 1));
	});
	$effect(() => {
		void tab;
		requests = undefined;
		void load();
	});

	const describe = (r: AliasRequest) =>
		r.kind === 'add' ? `the new alias for ${r.unit}` : `the request for “${r.current || r.alias_was}” (${r.unit})`;

	async function act(r: AliasRequest, verb: 'approve' | 'reject') {
		error = notice = feedbackError = '';
		if (verb === 'reject' && !feedback.trim()) {
			feedbackError = "Say why it's rejected: they'll see this.";
			document.getElementById(`feedback-${r.id}`)?.focus();
			return;
		}
		busy = true;
		const a = await admin<AdminError>('POST', `/alias-requests/${r.id}/${verb}`, verb === 'reject' ? { feedback } : undefined);
		busy = false;
		if (a.access === 'sign-in' || a.access === 'not-admin') {
			access = a.access;
			return;
		}
		if (a.status === 204) {
			notice = `${verb === 'approve' ? 'Approved' : 'Rejected'} ${describe(r)}.`;
			rejecting = undefined;
			feedback = '';
		} else {
			const m = a.status >= 400 && a.status < 500 && a.body?.message ? a.body.message : "Couldn't reach the server just now. Try again in a minute.";
			if (verb === 'reject') feedbackError = m;
			else error = m;
		}
		await load();
		refreshWaiting();
	}
</script>

<AdminPage title="Alias requests" {access}>
	<p class="status">
		Approving applies a request exactly as it was made, at once. Rejecting needs feedback for the person who asked.
		Requests can't be edited here; only the person who made one can change it.
	</p>
	<div class="tabs" role="group" aria-label="Show">
		<button type="button" class:secondary={tab !== 'waiting'} aria-pressed={tab === 'waiting'} onclick={() => ((tab = 'waiting'), (notice = ''))}>Waiting</button>
		<button type="button" class:secondary={tab !== 'closed'} aria-pressed={tab === 'closed'} onclick={() => ((tab = 'closed'), (notice = ''))}>Recently closed</button>
	</div>
	<div aria-live="polite">{#if notice}<p class="ok" role="status">{notice}</p>{/if}</div>
	{#if error}<p class="error" role="alert">{error}</p>{/if}

	<div class="list" data-testid="review-list">
		{#if requests && requests.length === 0}
			<p class="status">{tab === 'waiting' ? 'Nothing is waiting for review.' : 'No closed requests yet.'}</p>
		{:else if !requests}
			<p class="status" role="status">Loading…</p>
		{/if}
		{#each requests ?? [] as r (r.id)}
			<RequestCard {r} {timeZone} {several} level={2}>
				{#snippet actions()}
					{#if r.status === 'waiting'}
						{#if rejecting === r.id}
							<form
								class="reject"
								novalidate
								onsubmit={(ev) => {
									ev.preventDefault();
									void act(r, 'reject');
								}}
							>
								<label for="feedback-{r.id}">Feedback for the person who asked <span class="required">required</span></label>
								<textarea
									id="feedback-{r.id}"
									bind:value={feedback}
									maxlength={MAX_TEXT}
									rows="2"
									required
									aria-invalid={feedbackError ? 'true' : undefined}
									aria-describedby={feedbackError ? `feedback-err-${r.id}` : undefined}
								></textarea>
								{#if feedbackError}<p class="field-error" id="feedback-err-{r.id}" role="alert">{feedbackError}</p>{/if}
								<div class="buttons">
									<button type="submit" class="danger" disabled={busy}>Reject</button>
									<button type="button" class="secondary" onclick={() => ((rejecting = undefined), (feedbackError = ''))}>Cancel</button>
								</div>
							</form>
						{:else}
							<button type="button" disabled={busy || !!r.now_aliased_as} onclick={() => act(r, 'approve')} aria-label="Approve: {describe(r)}">Approve</button>
							<button
								type="button"
								class="secondary"
								disabled={busy}
								onclick={() => ((rejecting = r.id), (feedback = ''), (feedbackError = ''))}
								aria-label="Reject: {describe(r)}">Reject…</button
							>
						{/if}
					{/if}
				{/snippet}
			</RequestCard>
		{/each}
	</div>
</AdminPage>

<style>
	.status {
		color: var(--muted);
		max-width: var(--measure);
	}
	.tabs {
		display: flex;
		gap: var(--space-sm);
		margin: 0 0 var(--space-sm);
	}
	.list {
		max-width: var(--measure-wide);
	}
	.reject {
		width: 100%;
		max-width: var(--measure-narrow);
	}
	.reject label {
		display: block;
		margin-bottom: var(--space-2xs);
	}
	textarea {
		font: inherit;
		color: inherit;
		background: var(--bg);
		border: var(--border-width) solid var(--muted);
		border-radius: var(--radius-small);
		padding: var(--space-xs) var(--space-sm);
		width: 100%;
	}
	.buttons {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-sm);
		margin-top: var(--space-xs);
	}
</style>
