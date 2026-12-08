<script lang="ts">
	// A request for a radio's alias, a change to it or its deletion (R132), or
	// an edit of one's own waiting request (R134), as PagerArchive's M6 form
	// is. The alias is checked as typed by the server's rule (R133); the
	// server checks everything again and says what's wrong.
	import { untrack } from 'svelte';
	import { aliasProblem, editRequest, MAX_TEXT, noteProblem, refusalText, submitRequest, type AliasRequest } from './requests.ts';

	let {
		kind,
		system,
		unit,
		current = '',
		existing,
		onDone,
		onCancel
	}: {
		kind: AliasRequest['kind'];
		system: number;
		unit: number;
		/** The radio's alias now, to start a change from. */
		current?: string;
		/** The waiting request being edited. */
		existing?: AliasRequest;
		onDone: (message: string) => void;
		onCancel?: () => void;
	} = $props();

	const uid = $props.id();
	const start = untrack(() => ({ existing, current }));
	let alias = $state(start.existing?.alias ?? start.current ?? '');
	let note = $state(start.existing?.note ?? '');
	let problems: { alias?: string; note?: string } = $state({});
	let error = $state('');
	let busy = $state(false);

	const heading = $derived(
		existing ? 'Edit your request' : kind === 'add' ? 'Suggest an alias' : kind === 'delete' ? 'Ask for its alias to be deleted' : 'Suggest a better alias'
	);

	async function submit(ev: SubmitEvent) {
		ev.preventDefault();
		error = '';
		problems = { alias: kind === 'delete' ? undefined : aliasProblem(alias), note: noteProblem(note) };
		if (problems.alias || problems.note) {
			document.getElementById(problems.alias ? `${uid}-alias` : `${uid}-note`)?.focus();
			return;
		}
		busy = true;
		const body = kind === 'delete' ? { note } : { alias, note };
		const a = existing ? await editRequest(existing.id, body) : await submitRequest({ kind, system, unit, ...body });
		busy = false;
		if (a.status >= 200 && a.status < 300) {
			onDone(existing ? 'Your request was saved. It waits for an admin to review it.' : 'Your request was sent. An admin will review it; follow it in My requests.');
			return;
		}
		error = refusalText(a);
	}
</script>

<form class="request-form" novalidate onsubmit={submit} aria-labelledby="{uid}-h" data-testid="request-form">
	<h2 id="{uid}-h">{heading}</h2>
	{#if kind !== 'delete'}
		<div class="field">
			<label for="{uid}-alias">Alias <span class="required">required</span></label>
			<input
				id="{uid}-alias"
				bind:value={alias}
				required
				autocomplete="off"
				aria-invalid={problems.alias ? 'true' : undefined}
				aria-describedby={[`${uid}-alias-hint`, problems.alias ? `${uid}-alias-error` : ''].filter(Boolean).join(' ')}
			/>
			<p class="field-hint" id="{uid}-alias-hint">What the radio is, as it's known on air, such as Engine 7 or Tanker 2.</p>
			{#if problems.alias}<p class="field-error" id="{uid}-alias-error">{problems.alias}</p>{/if}
		</div>
	{:else}
		<p class="field-hint">An admin reviews the request before the alias is deleted. Its calls then show its radio ID.</p>
	{/if}
	<div class="field">
		<label for="{uid}-note">Note for the admins</label>
		<textarea
			id="{uid}-note"
			bind:value={note}
			maxlength={MAX_TEXT}
			rows="2"
			aria-invalid={problems.note ? 'true' : undefined}
			aria-describedby={problems.note ? `${uid}-note-error` : undefined}
		></textarea>
		{#if problems.note}<p class="field-error" id="{uid}-note-error">{problems.note}</p>{/if}
	</div>
	{#if error}<p class="error" role="alert">{error}</p>{/if}
	<div class="actions">
		<button type="submit" disabled={busy}>{existing ? 'Save request' : 'Send request'}</button>
		{#if onCancel}<button type="button" class="secondary" onclick={onCancel}>Cancel</button>{/if}
	</div>
</form>

<style>
	.request-form {
		margin: var(--space-md) 0;
		padding: var(--space-md);
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius-badge);
		background: var(--surface);
		max-width: var(--measure-narrow);
	}
	h2 {
		font-size: var(--text-lg);
		margin: 0 0 var(--space-sm);
	}
	.field {
		margin: var(--space-sm) 0;
	}
	.field label {
		display: block;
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
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-sm);
		margin-top: var(--space-sm);
	}
</style>
