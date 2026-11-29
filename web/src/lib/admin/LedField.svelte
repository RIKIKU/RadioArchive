<script lang="ts">
	// An LED colour field (SPEC.md R22; ADR 0006, ADR 0062), for a
	// talkgroup, a tag, a group or a system: any hex colour (#rrggbb), typed
	// or picked with the swatch, or one of ArchiveUx's presets in one tap,
	// None, or not set (taken from elsewhere).
	//
	// Under it, a preview of the colour in each look and theme (Harbour and
	// Console, light and dark), each on its own surface, from the server's
	// GET /led-colour, which works out the four (ADR 0062). It says plainly
	// when, and where, a colour was adjusted to reach 3:1, and to what.
	import { admin, type AdminError } from './api.ts';
	import { isHex, isPreset, presets } from '#lib/led.ts';

	interface Drawn {
		look: 'harbour' | 'console';
		theme: 'light' | 'dark';
		colour: string;
		adjusted: boolean;
		contrast: number;
		surfaces: { bg: string; surface: string; hover: string };
	}

	interface Props {
		/** The input's id; its hint, error and preview hang off it. */
		id: string;
		/** As typed: '' is not set, 'none', a preset's name or #rrggbb. */
		value: string;
		/** What not set means here, for its button ("Not set", "From its tag: red"). */
		unsetLabel: string;
		hint?: string;
		error?: string;
	}
	let { id, value = $bindable(), unsetLabel, hint, error }: Props = $props();

	const lookName = { harbour: 'Harbour', console: 'Console' };
	const v = $derived(value.trim().toLowerCase());
	let preview: Drawn[] | undefined = $state();
	let previewFailed = $state(false);

	// The preview follows what's typed, a moment after the typing stops.
	$effect(() => {
		const colour = v;
		preview = undefined;
		previewFailed = false;
		if (!isHex(colour) && !isPreset(colour)) return;
		let stale = false;
		const t = setTimeout(async () => {
			const a = await admin<{ colour: string; looks: Drawn[] } | AdminError>('GET', `/led-colour?colour=${encodeURIComponent(colour)}`);
			if (stale) return;
			if (a.status === 200 && a.body && 'looks' in a.body) preview = a.body.looks;
			else previewFailed = true;
		}, 250);
		return () => {
			stale = true;
			clearTimeout(t);
		};
	});

	const adjusted = $derived(preview?.filter((d) => d.adjusted) ?? []);
	const where = (ds: Drawn[]) => {
		const names = ds.map((d) => `${lookName[d.look]} ${d.theme}`);
		return names.length <= 1 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
	};
	const said = $derived(
		!preview
			? ''
			: isPreset(v)
				? `${v[0].toUpperCase()}${v.slice(1)} is a preset: each look and theme draws it in its own shade, measured at 3:1.`
				: adjusted.length === 0
					? 'Shown as entered in every look and theme: it reaches 3:1 on each.'
					: `Adjusted to stay visible in ${where(adjusted)}: the hue is kept and the lightness moved only as far as 3:1 needs. Elsewhere it's shown as entered.`
	);
	const describedBy = $derived([`${id}-hint`, preview ? `${id}-preview` : '', error ? `${id}-error` : ''].filter(Boolean).join(' '));
</script>

<div class="field">
	<label for={id}>LED colour</label>
	<div class="entry">
		<input
			{id}
			bind:value
			autocomplete="off"
			spellcheck="false"
			maxlength="16"
			placeholder="#1b2a4a"
			aria-invalid={error ? 'true' : undefined}
			aria-describedby={describedBy}
		/>
		<input
			type="color"
			class="swatch"
			aria-label="Pick an LED colour"
			value={isHex(v) ? v : '#000000'}
			oninput={(e) => (value = e.currentTarget.value)}
		/>
	</div>
	<div class="presets" role="group" aria-label="LED colour presets">
		<button type="button" class="secondary" aria-pressed={v === ''} onclick={() => (value = '')}>{unsetLabel}</button>
		<button type="button" class="secondary" aria-pressed={v === 'none'} onclick={() => (value = 'none')}>None</button>
		{#each presets as p (p)}
			<button type="button" class="secondary" aria-pressed={v === p} onclick={() => (value = p)}><span class="led" data-led={p} aria-hidden="true"></span>{p}</button>
		{/each}
	</div>
	<p class="field-hint" id="{id}-hint">
		{#if hint}{hint}{' '}{/if}A hex colour such as #1b2a4a, or a preset. Where a colour would be hard to see, it's made lighter or darker there to reach 3:1.
	</p>
	{#if preview && preview.length}
		<div class="preview" id="{id}-preview">
			<ul>
				{#each preview as d (`${d.look}-${d.theme}`)}
					<li>
						<span class="tile" style:background={d.surfaces.surface} aria-hidden="true"><span class="led big" style:background={d.colour}></span></span>
						<span class="what">
							<span class="where">{lookName[d.look]} {d.theme}</span>
							<span class="how">{#if d.adjusted}{d.theme === 'dark' ? 'Lightened' : 'Darkened'} to {d.colour}{:else}As entered{/if}</span>
						</span>
					</li>
				{/each}
			</ul>
			<p class="said" aria-live="polite">{said}</p>
		</div>
	{:else if previewFailed}
		<p class="field-hint">Couldn't show the preview just now.</p>
	{/if}
	{#if error}<p class="field-error" id="{id}-error">{error}</p>{/if}
</div>

<style>
	.entry {
		display: flex;
		align-items: center;
		gap: var(--space-xs);
	}
	.entry input:not(.swatch) {
		flex: 1;
		min-width: 0;
		font-family: var(--font-mono);
	}
	.swatch {
		flex: none;
		width: var(--target);
		height: var(--target);
		padding: var(--space-3xs);
		border: var(--border-width) solid var(--control-border);
		border-radius: var(--radius-button);
		background: var(--surface);
		cursor: pointer;
	}
	.presets {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2xs);
		margin-top: var(--space-xs);
	}
	.presets button {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2xs);
		min-height: var(--target);
		padding: 0 var(--space-sm);
		font-size: var(--text-sm);
	}
	.presets button[aria-pressed='true'] {
		border-color: var(--accent);
		background: var(--accent-soft);
		color: var(--accent-soft-fg);
	}
	.preview ul {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(var(--field-narrow), 1fr));
		gap: var(--space-xs);
		margin: var(--space-xs) 0 0;
		padding: 0;
		list-style: none;
	}
	.preview li {
		display: flex;
		align-items: center;
		gap: var(--space-xs);
	}
	.tile {
		display: inline-flex;
		flex: none;
		align-items: center;
		justify-content: center;
		width: var(--target);
		height: var(--target);
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius-small);
	}
	.big {
		width: var(--icon-size);
		height: var(--icon-size);
	}
	.what {
		display: flex;
		flex-direction: column;
		min-width: 0;
		font-size: var(--text-sm);
	}
	.where {
		font-weight: var(--weight-strong);
	}
	.how {
		color: var(--muted);
	}
	.said {
		margin: var(--space-xs) 0 0;
		font-size: var(--text-sm);
	}
</style>
