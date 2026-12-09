<script lang="ts">
	// A radio's page (SPEC.md R131-R136; issue #205, ADR 0077): pressing a
	// unit where it's heard (the now-playing display, a Recent calls row, a
	// call's card) opens it. /units/5001, or /units/2.5001 where there are
	// several systems.
	//
	// - Everyone: the radio's alias, else its ID, its system, the range its
	//   calls show it by when it has no alias of its own, and its recent
	//   calls. A radio heard only on hidden talkgroups, or never heard, is
	//   "This unit isn't available", naming nothing (R32).
	// - Signed out: sign in to suggest an alias.
	// - A signed-in listener: suggest an alias for a radio with none, or a
	//   better one, or its deletion, for an admin to review; their waiting
	//   request for it instead, with Edit and Withdraw (R132-R134).
	// - An admin: sets the alias directly, the system and radio ID filled in
	//   (the admin API's units, R26), deletes it, and sees the radio's
	//   waiting requests and its history, which names people and so is
	//   theirs alone (R135, R136).
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { Banner, Confirm } from 'archiveux/components';
	import { useAccount } from '#lib/account/context.ts';
	import { admin, deploymentZone, whenOf } from '#lib/admin/api.ts';
	import { aliasProblem as adminAliasProblem } from '#lib/admin/units.ts';
	import RequestCard from '#lib/requests/RequestCard.svelte';
	import RequestForm from '#lib/requests/RequestForm.svelte';
	import {
		myRequests,
		refusalText,
		unitOf,
		withdrawRequest,
		type AliasRequest,
		type HistoryEntry,
		type Refusal,
		type Unit
	} from '#lib/requests/requests.ts';

	const acct = useAccount();
	const key = $derived(page.params.unit ?? '');

	let phase: 'loading' | 'shown' | 'unavailable' | 'failed' = $state('loading');
	let unit: Unit | undefined = $state();
	let timeZone = $state('UTC');
	let mine: AliasRequest | undefined = $state();
	let asking: AliasRequest['kind'] | undefined = $state();
	let editing = $state(false);
	let withdrawing = $state(false);
	let notice = $state('');
	let error = $state('');

	// The admin's part.
	let adminSystem: number | undefined = $state();
	let systems: { id: number; label: string }[] = $state([]);
	let ownAlias: string | null = $state(null);
	let typed = $state('');
	let typedProblem = $state('');
	let saving = $state(false);
	let deleting = $state(false);
	let history: HistoryEntry[] = $state([]);
	let waiting: AliasRequest[] = $state([]);

	const signedIn = $derived(!!acct?.who);
	const isAdmin = $derived(!!acct?.who?.admin);
	const radio = $derived(unit?.id ?? Number(key.split('.').pop()));
	const named = $derived(unit?.alias ?? null);
	const several = $derived(key.includes('.'));
	const signIn = $derived(`/auth/signin?return=${encodeURIComponent(page.url.pathname)}`);

	async function load() {
		const a = await unitOf(key);
		if (a.status === 200 && a.body && 'id' in a.body) {
			unit = a.body;
			phase = 'shown';
		} else phase = a.status === 404 ? 'unavailable' : 'failed';
	}

	async function loadMine() {
		if (!signedIn) return;
		const a = await myRequests();
		mine = a.body?.requests.find((r) => r.status === 'waiting' && r.unit === radio && (!unit || r.system.id === unit.system.id));
	}

	async function loadAdmin() {
		if (!isAdmin) return;
		const s = await admin<{ id: number; label: string }[]>('GET', '/systems');
		if (s.access !== 'open' || !s.body) return;
		systems = s.body;
		const [sys] = key.includes('.') ? key.split('.') : [];
		adminSystem = unit?.system.id ?? (sys ? Number(sys) : systems.length === 1 ? systems[0].id : undefined);
		if (adminSystem === undefined || !Number.isSafeInteger(radio) || radio <= 0) return;
		const [u, h] = await Promise.all([
			admin<{ alias: string }>('GET', `/systems/${adminSystem}/units/${radio}`),
			admin<{ history: HistoryEntry[]; requests: AliasRequest[] }>('GET', `/systems/${adminSystem}/units/${radio}/history`)
		]);
		ownAlias = u.status === 200 && u.body ? u.body.alias : null;
		typed = ownAlias ?? '';
		history = h.body?.history ?? [];
		waiting = h.body?.requests ?? [];
	}

	onMount(() => {
		void deploymentZone().then((z) => (timeZone = z));
	});
	$effect(() => {
		void key;
		phase = 'loading';
		void load();
	});
	$effect(() => {
		if (phase === 'shown' || phase === 'unavailable') {
			void loadMine();
			void loadAdmin();
		}
	});

	function done(message: string) {
		asking = undefined;
		editing = false;
		notice = message;
		void loadMine();
		void loadAdmin();
	}

	async function withdraw() {
		if (!mine) return;
		error = '';
		const a = await withdrawRequest(mine.id);
		withdrawing = false;
		if (a.status >= 200 && a.status < 300) {
			notice = 'Request withdrawn.';
			void loadMine();
		} else error = refusalText(a);
	}

	async function save(ev: SubmitEvent) {
		ev.preventDefault();
		error = notice = '';
		const s = typed.trim();
		typedProblem = !s ? 'Give the alias.' : (adminAliasProblem(s) ?? '');
		if (typedProblem) {
			document.getElementById('admin-alias')?.focus();
			return;
		}
		saving = true;
		const a = await admin<Refusal>('PUT', `/systems/${adminSystem}/units/${radio}`, { alias: s });
		saving = false;
		if (a.status === 200 || a.status === 201) {
			notice = ownAlias ? `Saved: ${radio} is “${s}” now.` : `Added: ${radio} is “${s}” now.`;
			await Promise.all([load(), loadAdmin()]);
		} else error = refusalText(a);
	}

	async function remove() {
		error = notice = '';
		const a = await admin<Refusal>('DELETE', `/systems/${adminSystem}/units/${radio}`);
		deleting = false;
		if (a.status === 204) {
			notice = `Deleted ${radio}'s alias: its calls show its radio ID.`;
			await Promise.all([load(), loadAdmin()]);
		} else error = refusalText(a);
	}

	const recentHref = $derived(`/recent?unit=${encodeURIComponent(key)}`);
	const actionOf = (h: HistoryEntry) =>
		h.action === 'created'
			? `Added as “${h.alias_after ?? ''}”`
			: h.action === 'deleted'
				? `Deleted “${h.alias_before ?? ''}”`
				: `Changed from “${h.alias_before ?? ''}” to “${h.alias_after ?? ''}”`;
	const whoOf = (h: HistoryEntry) => (h.requested_by ? `requested by ${h.requested_by}, approved by ${h.by}` : h.via === 'import' ? `imported by ${h.by}` : `by ${h.by}`);
</script>

<svelte:head><title>{named ?? (Number.isSafeInteger(radio) ? `Unit ${radio}` : 'Unit')} · RadioArchive</title></svelte:head>

{#if phase === 'loading'}
	<h1>Unit</h1>
	<p class="status" role="status">Loading…</p>
{:else if phase === 'failed'}
	<h1>Unit</h1>
	<Banner tone="error" role="alert"><p>Couldn't reach the server just now. Try again in a minute.</p></Banner>
{:else if phase === 'unavailable' && !isAdmin}
	<h1>This unit isn't available</h1>
	<p><a href="/recent">Recent calls</a></p>
{:else}
	<h1>{named ?? `Unit ${radio}`}</h1>
	{#if unit}
		<p class="facts">
			<span>Radio ID {unit.id}</span>
			{#if several}<span class="sep" aria-hidden="true">·</span><span>{unit.system.name || unit.system.label}</span>{/if}
		</p>
		{#if !named && unit.in}<p class="status">Its calls show it as {unit.in}, from a range of radios.</p>{/if}
		{#if !named && !unit.in}<p class="status">It has no alias yet: its calls show its radio ID.</p>{/if}
		<p><a href={recentHref}>Recent calls from this unit</a></p>
	{:else}
		<!-- An admin on a radio listeners aren't shown. -->
		<p class="status">No call listeners may hear has this radio, so listeners aren't shown this page.</p>
	{/if}

	<div aria-live="polite">{#if notice}<p class="ok" role="status">{notice}</p>{/if}</div>
	{#if error}<p class="error" role="alert">{error}</p>{/if}

	{#if isAdmin}
		<section class="panel" aria-labelledby="admin-heading">
			<h2 id="admin-heading">{ownAlias ? 'Edit the alias' : 'Add this unit'}</h2>
			{#if adminSystem === undefined}
				<p class="status">Choose the system on the <a href="/admin/units">Units</a> page.</p>
			{:else}
				<form novalidate onsubmit={save}>
					<p class="facts">
						<span>{systems.find((s) => s.id === adminSystem)?.label ?? adminSystem}</span><span class="sep" aria-hidden="true">·</span><span>Radio ID {radio}</span>
					</p>
					<div class="field">
						<label for="admin-alias">Alias <span class="required">required</span></label>
						<input
							id="admin-alias"
							autocomplete="off"
							required
							bind:value={typed}
							aria-invalid={typedProblem ? 'true' : undefined}
							aria-describedby={typedProblem ? 'admin-alias-error' : 'admin-alias-hint'}
						/>
						{#if typedProblem}<p class="field-error" id="admin-alias-error">{typedProblem}</p>{:else}<p class="field-hint" id="admin-alias-hint">It shows at once, with no review.</p>{/if}
					</div>
					<div class="buttons">
						<button type="submit" disabled={saving}>{ownAlias ? 'Save' : 'Add the unit'}</button>
						{#if ownAlias}<button type="button" class="secondary" onclick={() => (deleting = true)}>Delete alias…</button>{/if}
					</div>
				</form>
				{#if waiting.length}
					<h3>Waiting requests</h3>
					{#each waiting as r (r.id)}<RequestCard {r} {timeZone} {several} level={3} />{/each}
					<p><a href="/admin/requests">Review them in Alias requests</a></p>
				{/if}
				<h3>History</h3>
				<p class="hint">Only admins see this.</p>
				{#if history.length === 0}
					<p class="status">No changes recorded yet.</p>
				{:else}
					<ol class="history">
						{#each history as h (h.id)}
							<li>
								<strong>{actionOf(h)}</strong>
								<div class="by">{whoOf(h)} · <time datetime={h.at}>{whenOf(h.at, timeZone)}</time></div>
							</li>
						{/each}
					</ol>
				{/if}
			{/if}
		</section>
	{:else if unit && !signedIn}
		<section class="panel" aria-labelledby="suggest-heading">
			<h2 id="suggest-heading">{named ? 'Know a better alias?' : 'Know what this radio is?'}</h2>
			<p>Sign in to suggest {named ? 'a better alias' : 'an alias'}. An admin reviews every suggestion.</p>
			<p><a class="button" href={signIn}>Sign in</a></p>
		</section>
	{:else if unit && mine}
		<section aria-labelledby="mine-heading">
			<h2 id="mine-heading">Your request</h2>
			{#if editing}
				<RequestForm kind={mine.kind} system={unit.system.id} unit={unit.id} existing={mine} onDone={done} onCancel={() => (editing = false)} />
			{:else}
				<RequestCard r={mine} {timeZone} {several} level={3}>
					{#snippet actions()}
						{#if withdrawing}
							<span>Withdraw this request?</span>
							<button type="button" class="danger" onclick={withdraw}>Withdraw</button>
							<button type="button" class="secondary" onclick={() => (withdrawing = false)}>Don't</button>
						{:else}
							<button type="button" class="secondary" onclick={() => ((editing = true), (notice = ''))}>Edit</button>
							<button type="button" class="secondary" onclick={() => (withdrawing = true)}>Withdraw</button>
						{/if}
					{/snippet}
				</RequestCard>
			{/if}
			<p><a href="/requests">My requests</a></p>
		</section>
	{:else if unit}
		{#if asking}
			<RequestForm kind={asking} system={unit.system.id} unit={unit.id} current={asking === 'change' ? (named ?? '') : ''} onDone={done} onCancel={() => (asking = undefined)} />
		{:else}
			<div class="buttons">
				{#if named}
					<button type="button" onclick={() => ((asking = 'change'), (notice = ''))}>Suggest a better alias</button>
					<button type="button" class="secondary" onclick={() => ((asking = 'delete'), (notice = ''))}>Ask for it to be deleted</button>
				{:else}
					<button type="button" onclick={() => ((asking = 'add'), (notice = ''))}>Suggest an alias</button>
				{/if}
			</div>
			<p class="hint">An admin reviews every suggestion. Follow yours in <a href="/requests">My requests</a>.</p>
		{/if}
	{/if}
{/if}

{#if deleting}
	<Confirm
		title="Delete {radio}'s alias?"
		confirmLabel="Delete alias"
		modal
		onconfirm={remove}
		oncancel={() => (deleting = false)}
	>
		<p>“{ownAlias}” goes, and its calls show its radio ID. Waiting requests to change it are closed.</p>
	</Confirm>
{/if}

<style>
	.facts {
		color: var(--muted);
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2xs) var(--space-xs);
		margin: var(--space-2xs) 0;
	}
	.status,
	.hint {
		color: var(--muted);
	}
	.hint {
		font-size: var(--text-sm);
	}
	.panel {
		max-width: var(--measure);
	}
	.buttons {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-sm);
		margin: var(--space-sm) 0;
	}
	h3 {
		font-size: var(--text-base);
		margin: var(--space-lg) 0 var(--space-2xs);
	}
	.history {
		list-style: none;
		padding: 0;
		margin: 0;
	}
	.history > li {
		padding: var(--space-sm) 0;
		border-bottom: var(--border-width) solid var(--border);
		overflow-wrap: anywhere;
	}
	.by {
		color: var(--muted);
		font-size: var(--text-sm);
	}
</style>
