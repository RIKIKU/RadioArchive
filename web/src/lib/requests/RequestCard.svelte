<script lang="ts">
	// One alias request (R132-R135; ADR 0077), as PagerArchive's M6 shows one:
	// what's asked, the radio's alias now beside the one asked for, its marks
	// (changed since requested; an add whose radio has an alias now) and its
	// status. Actions come from the page.
	import type { Snippet } from 'svelte';
	import { whenOf } from '#lib/admin/api.ts';
	import { rowsOf, statusText, titleOf, unitHref, type AliasRequest } from './requests.ts';

	let {
		r,
		timeZone,
		several = false,
		actions,
		level = 2
	}: { r: AliasRequest; timeZone: string; several?: boolean; actions?: Snippet; level?: 2 | 3 } = $props();

	const title = $derived(titleOf(r));
	const rows = $derived(rowsOf(r));
</script>

<article class="request" data-testid="alias-request" data-status={r.status}>
	<div class="head">
		<svelte:element this={`h${level}`} class="title"><a href={unitHref(r.unit, several ? r.system.id : undefined)}>{title}</a></svelte:element>
		<span class="tag" class:warn={r.status === 'rejected'} data-testid="request-status">{statusText[r.status]}</span>
		{#if r.changed_since_requested}<span class="tag warn">Changed since requested</span>{/if}
	</div>
	{#if several}<p class="meta">{r.system.name || r.system.label}</p>{/if}
	{#if r.now_aliased_as}
		<p class="mark">{r.unit} now has the alias “{r.now_aliased_as}”: this request can't be approved.</p>
	{/if}
	<table>
		<caption class="visually-hidden">Current and proposed alias</caption>
		<thead><tr><th scope="col">Field</th><th scope="col">Current</th><th scope="col">Proposed</th></tr></thead>
		<tbody>
			{#each rows as row (row.field)}
				<tr class:changed={row.changed}>
					<th scope="row">{row.field}</th>
					<td>{row.cur || '—'}</td>
					<td>{row.changed ? row.next : 'Unchanged'}</td>
				</tr>
			{/each}
		</tbody>
	</table>
	{#if r.note}<p class="text"><span class="label">Note:</span> {r.note}</p>{/if}
	{#if r.feedback}<p class="text feedback"><span class="label">Feedback:</span> {r.feedback}</p>{/if}
	<p class="meta">
		{#if r.requested_by}Requested by {r.requested_by} ·{/if}
		<time datetime={r.created_at}>{whenOf(r.created_at, timeZone)}</time>
		{#if r.updated_at !== r.created_at && r.status === 'waiting'}· edited <time datetime={r.updated_at}>{whenOf(r.updated_at, timeZone)}</time>{/if}
		{#if r.closed_at}· {statusText[r.status].toLowerCase()} <time datetime={r.closed_at}>{whenOf(r.closed_at, timeZone)}</time>{/if}
		{#if r.reviewed_by}by {r.reviewed_by}{/if}
	</p>
	{#if actions}<div class="actions">{@render actions()}</div>{/if}
</article>

<style>
	.request {
		padding: var(--space-sm) 0;
		border-bottom: var(--border-width) solid var(--border);
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2xs) var(--space-sm);
		align-items: center;
	}
	.title {
		font-size: var(--text-base);
		margin: 0;
		overflow-wrap: anywhere;
	}
	.tag {
		font-size: var(--text-xs);
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius-pill);
		padding: 0 var(--space-sm);
	}
	.tag.warn,
	.mark {
		background: var(--warn-bg);
		color: var(--warn-fg);
		border-color: var(--warn-fg);
	}
	.mark {
		padding: var(--space-2xs) var(--space-sm);
		border-radius: var(--radius-small);
		margin: var(--space-xs) 0;
		font-size: var(--text-sm);
	}
	table {
		border-collapse: collapse;
		margin: var(--space-xs) 0;
		width: 100%;
		max-width: var(--measure-narrow);
		font-size: var(--text-md);
	}
	th,
	td {
		text-align: left;
		padding: var(--space-2xs) var(--space-sm) var(--space-2xs) 0;
		vertical-align: top;
		overflow-wrap: anywhere;
	}
	thead th {
		color: var(--muted);
		font-weight: var(--weight-strong);
		border-bottom: var(--border-width) solid var(--border);
	}
	tbody th {
		font-weight: var(--weight-normal);
		color: var(--muted);
	}
	tr.changed td:last-child {
		font-weight: var(--weight-strong);
		background: var(--highlight);
	}
	.text {
		margin: var(--space-2xs) 0;
		overflow-wrap: anywhere;
		white-space: pre-line;
	}
	.label {
		color: var(--muted);
	}
	.feedback {
		border-left: var(--rule-width) solid var(--accent);
		padding-left: var(--space-sm);
	}
	.meta {
		color: var(--muted);
		font-size: var(--text-sm);
		margin: var(--space-2xs) 0;
		overflow-wrap: anywhere;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-xs);
		align-items: flex-start;
		margin-top: var(--space-xs);
	}
</style>
