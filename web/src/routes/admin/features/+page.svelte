<script lang="ts">
	// The Features page (SPEC.md R143-R143f; ADR 0082), an admin page: each
	// feature being tried out, and who can see it: Off, Admins, Chosen
	// testers or Everyone. One choice, saved at once, working straight away.
	// The features are declared in the code (internal/features), so nobody
	// makes one up here. The same shape and words as PagerArchive's.
	//
	// The four choices are radio buttons drawn as one group of whole targets
	// (two by two on a phone), the chosen one with a tick and a heavier edge
	// as well as the accent colour. The testers, and a box that finds people
	// by name or email, show only while Chosen testers is the choice.
	import { onMount } from 'svelte';
	import { Banner, Icon } from 'archiveux/components';
	import AdminPage from '#lib/admin/AdminPage.svelte';
	import { admin, type Access, type AdminError } from '#lib/admin/api.ts';
	import { accountLabel, matches, type Account } from '#lib/admin/accounts.ts';
	import { choices, labelOf, saysOf, type FeatureAccess, type FeatureState, type Tester } from '#lib/admin/features.ts';
	import { adminIcons } from '#lib/admin/icons.ts';

	let access: Access = $state('checking');
	let list: FeatureState[] | undefined = $state();
	let failed = $state('');
	/** Each feature's own message: saved, or what went wrong. */
	let said: Record<string, string> = $state({});
	let missed: Record<string, string> = $state({});
	let saving = $state('');

	onMount(async () => {
		const r = await admin<{ features: FeatureState[] } & AdminError>('GET', '/features');
		access = r.access;
		if (r.access !== 'open') return;
		if (r.status === 200 && r.body?.features) list = r.body.features;
		else failed = r.body?.message ?? "Couldn't read the features just now. Try again in a minute.";
	});

	// The radio's accounts, to choose testers from: asked for once, when
	// Chosen testers is a choice on the page.
	let people: Account[] | undefined = $state();
	let peopleFailed = $state('');
	let find: Record<string, string> = $state({});
	$effect(() => {
		if (people || peopleFailed || !list?.some((f) => f.access === 'testers')) return;
		void admin<Account[]>('GET', '/accounts').then((r) => {
			if (r.status === 200 && r.body) people = r.body;
			else peopleFailed = "Couldn't read the accounts just now, to find people. Try again in a minute.";
		});
	});

	/** Who can be chosen for f and matches what's typed: active accounts, not admins (who always count) or those chosen already. */
	function found(f: FeatureState, text: string): Account[] {
		if (!text.trim() || !people) return [];
		const chosen = new Set(f.testers.map((t) => t.id));
		return people.filter((a) => a.status === 'active' && a.role !== 'admin' && !chosen.has(a.id) && matches(a, text)).slice(0, 8);
	}

	function replace(f: FeatureState) {
		list = list?.map((x) => (x.key === f.key ? f : x));
	}

	/** Sends one change, and puts the feature as the server now has it in place. */
	async function send(f: FeatureState, method: string, path: string, body: unknown, done: (got: FeatureState) => string): Promise<boolean> {
		saving = f.key;
		said[f.key] = missed[f.key] = '';
		const r = await admin<FeatureState & AdminError>(method, `/features/${encodeURIComponent(f.key)}${path}`, body);
		saving = '';
		if (r.access === 'sign-in' || r.access === 'not-admin') {
			access = r.access;
			return false;
		}
		if (r.status === 200 && r.body?.key) {
			replace(r.body);
			said[f.key] = done(r.body);
			return true;
		}
		missed[f.key] = r.body?.message ?? `Couldn't reach the server just now. Nothing changed for ${f.name}. Try again in a minute.`;
		return false;
	}

	function choose(f: FeatureState, a: FeatureAccess) {
		if (a === f.access) return;
		void send(f, 'PUT', '', { access: a }, (got) => `Saved: ${got.name}, ${labelOf(got.access)}.`);
	}

	async function addTester(f: FeatureState, a: Account) {
		const name = accountLabel(a);
		if (await send(f, 'PUT', `/testers/${encodeURIComponent(a.id)}`, undefined, (got) => `${name} can see ${got.name} now.`)) {
			find[f.key] = '';
			document.getElementById(`find-${f.key}`)?.focus();
		}
	}

	async function removeTester(f: FeatureState, t: Tester) {
		if (await send(f, 'DELETE', `/testers/${encodeURIComponent(t.id)}`, undefined, (got) => `${t.name} can't see ${got.name} now, unless it's for everyone.`)) {
			document.getElementById(`find-${f.key}`)?.focus();
		}
	}
</script>

<AdminPage title="Features" {access}>
	<p class="intro">Features being tried out, and who can see each. A change works at once. Anyone it's hidden from sees no trace of it.</p>
	{#if failed}
		<div class="failed"><Banner tone="error" role="alert"><p>{failed}</p></Banner></div>
	{/if}
	{#if list && list.length === 0}
		<div class="card none" role="status">
			<p><strong>Nothing is being tried out</strong></p>
			<p class="muted">A new feature shows here while it's being tried out, and goes once it's open to everyone for good.</p>
		</div>
	{/if}
	{#each list ?? [] as f (f.key)}
		<section class="card" aria-labelledby="name-{f.key}" data-testid="feature-{f.key}">
			<h2 id="name-{f.key}">{f.name}</h2>
			<p class="muted">{f.description}</p>
			<fieldset aria-describedby="says-{f.key}">
				<legend>Who can see this?</legend>
				<div class="choices">
					{#each choices as c (c.access)}
						<label class="choice">
							<input type="radio" name="access-{f.key}" value={c.access} checked={f.access === c.access} disabled={saving === f.key} onchange={() => choose(f, c.access)} />
							{#if f.access === c.access}<span class="mark" aria-hidden="true"><Icon svg={adminIcons.check} /></span>{/if}
							<span>{c.label}</span>
						</label>
					{/each}
				</div>
				<p class="muted says" id="says-{f.key}">{saysOf(f.access)}</p>
			</fieldset>
			{#if f.access === 'testers'}
				<div class="testers">
					<h3 id="testers-{f.key}">Chosen testers</h3>
					{#if f.testers.length > 0}
						<ul aria-labelledby="testers-{f.key}">
							{#each f.testers as t (t.id)}
								<li>
									<span class="who">{t.name}</span>
									<button type="button" class="secondary" aria-label="Remove {t.name}" disabled={saving === f.key} onclick={() => removeTester(f, t)}>Remove</button>
								</li>
							{/each}
						</ul>
					{:else}
						<p class="muted nobody">Nobody chosen yet, so only admins see it.</p>
					{/if}
					<div class="field find">
						<label for="find-{f.key}">Add a tester by name or email</label>
						<input id="find-{f.key}" type="search" bind:value={find[f.key]} autocomplete="off" autocapitalize="off" spellcheck="false" maxlength="80" aria-describedby="find-hint-{f.key}" />
						<p class="field-hint" id="find-hint-{f.key}">Admins always count among the testers, so they aren't offered. Only people who have signed in can be chosen.</p>
					</div>
					{#if peopleFailed}<p class="error" role="alert">{peopleFailed}</p>{/if}
					{#if find[f.key]?.trim()}
						{@const matching = found(f, find[f.key])}
						{#if matching.length > 0}
							<ul class="found" aria-label="People found">
								{#each matching as a (a.id)}
									{@const name = accountLabel(a)}
									<li>
										<span class="who">{name}{#if a.name.trim() && a.email}<small>{a.email}</small>{/if}</span>
										<button type="button" class="secondary" aria-label="Add {name}" disabled={saving === f.key} onclick={() => addTester(f, a)}><Icon svg={adminIcons.add} />Add</button>
									</li>
								{/each}
							</ul>
						{:else if people}
							<p class="muted">Nobody else matches “{find[f.key].trim()}”.</p>
						{:else if !peopleFailed}
							<p class="muted">Finding people…</p>
						{/if}
					{/if}
				</div>
			{/if}
			{#if missed[f.key]}<p class="error" role="alert">{missed[f.key]}</p>{/if}
			<p class="saved" role="status">{said[f.key] ?? ''}</p>
		</section>
	{/each}
</AdminPage>

<style>
	.intro {
		max-width: var(--measure);
	}
	.failed {
		margin: var(--space-sm) 0;
	}
	.card {
		margin-top: var(--space-lg);
		padding: var(--space-md) var(--space-lg);
		max-width: var(--measure-wide);
		background: var(--surface);
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius);
	}
	.none p {
		margin: 0;
	}
	h2 {
		font-size: var(--text-lg);
		margin: 0 0 var(--space-2xs);
	}
	h3 {
		font-size: var(--text-md);
		margin: 0 0 var(--space-xs);
	}
	.muted {
		margin: 0;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	fieldset {
		min-width: 0;
		margin: var(--space-md) 0 0;
		padding: 0;
		border: 0;
	}
	legend {
		padding: 0 0 var(--space-xs);
		font-size: var(--text-sm);
		font-weight: var(--weight-strong);
	}
	/* One row of four on a desktop, two by two on a phone. The choice is
	   told by a tick and a heavier edge as well as its colour. */
	.choices {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: var(--space-xs);
	}
	.choice {
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		gap: var(--space-2xs);
		min-height: var(--target);
		padding: var(--space-2xs) var(--space-sm);
		border: var(--border-width) solid var(--control-border);
		border-radius: var(--radius-button);
		background: var(--bg);
		text-align: center;
		cursor: pointer;
	}
	.choice:hover {
		background: var(--hover);
	}
	.choice input {
		position: absolute;
		inset: 0;
		margin: 0;
		opacity: 0;
		cursor: pointer;
	}
	.choice:has(input:checked) {
		border: var(--border-width-strong) solid var(--accent);
		background: var(--accent-soft);
		color: var(--accent-soft-fg);
		font-weight: var(--weight-strong);
	}
	.choice:has(input:focus-visible) {
		outline: var(--focus-width) solid var(--focus);
		outline-offset: var(--focus-offset);
	}
	.choice:has(input:disabled) {
		opacity: var(--disabled-opacity);
		cursor: default;
	}
	.mark {
		display: inline-flex;
		flex: none;
	}
	.says {
		margin-top: var(--space-xs);
	}
	.testers {
		margin-top: var(--space-md);
		padding-top: var(--space-md);
		border-top: var(--border-width) solid var(--border);
	}
	ul {
		margin: 0 0 var(--space-md);
		padding: 0;
		list-style: none;
	}
	li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-sm);
		min-height: var(--target);
	}
	li + li {
		border-top: var(--border-width) solid var(--border);
	}
	.who {
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.who small {
		display: block;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	li button {
		flex: none;
		gap: var(--space-2xs);
	}
	.nobody {
		margin-bottom: var(--space-md);
	}
	.find {
		max-width: var(--measure);
		margin: 0;
	}
	.found {
		margin-top: var(--space-xs);
	}
	.saved {
		margin: var(--space-sm) 0 0;
		font-size: var(--text-sm);
	}
	.saved:empty {
		display: none;
	}
	.error {
		color: var(--danger-text);
	}
	@media (max-width: 47.99rem) {
		.card {
			padding: var(--space-md);
		}
		.choices {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
</style>
