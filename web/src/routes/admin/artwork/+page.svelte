<script lang="ts">
	// The Artwork page (SPEC.md R118-R123, A55; issue #195, ADR 0061), an
	// admin page: a picture for each call, on the phone's media card (Android
	// Auto shows it full-bleed behind the title, as music apps' album art) and
	// beside the name on the Listen page. In four sections:
	//
	// - A talkgroup's picture: find one (hidden ones too), see the car's card
	//   as it will be and why that picture, name its region, upload a picture
	//   of its own or take it away.
	// - Agencies' logos: each group's picture.
	// - Regions: the GeoJSON of regions (a fire service's districts, say),
	//   the property that names them, read in the browser before it's sent,
	//   the data's credit, and each region's map, drawn by the server.
	// - Suggested regions: from talkgroups' names, each used only when the
	//   admin says, one talkgroup at a time (R50: no bulk editing).
	//
	// The page explains the ideal pictures (square, at least 512 px, PNG or
	// SVG with a clear background for logos) and takes whatever is uploaded:
	// the server centres it on a square. Uploads go as they are; the admin
	// API answers what it kept and what to know about it. Previews come from
	// the admin API, uncached.
	import { onMount, tick } from 'svelte';
	import { Banner, Confirm } from 'archiveux/components';
	import AdminPage from '#lib/admin/AdminPage.svelte';
	import { admin, deploymentZone, whenOf, type Access, type AdminError } from '#lib/admin/api.ts';
	import type { Label, Table, TableRow } from '#lib/admin/talkgroups.ts';
	import {
		IDEAL_SIDE,
		MAX_REGIONS_MB,
		MAX_SIDE,
		MAX_UPLOAD_MB,
		PICTURE_TYPES,
		likelyName,
		propertiesOf,
		send,
		talkgroupWords,
		type Picture,
		type Regions,
		type RegionsUpload,
		type Suggestion,
		type Upload
	} from '#lib/admin/artwork.ts';
	import { pageTheme } from '#lib/artwork.svelte.ts';

	const theme = pageTheme();
	let access: Access = $state('checking');
	let talkgroups: TableRow[] = $state([]);
	let groups: Label[] = $state([]);
	let regions: Regions | undefined = $state();
	let suggestions: Suggestion[] = $state([]);
	let timeZone = $state('UTC');
	/** Bumped after each change, so previews are asked again. */
	let fresh = $state(0);

	async function load() {
		const [t, g, r, s] = await Promise.all([
			admin<Table>('GET', '/talkgroups'),
			admin<Label[]>('GET', '/groups'),
			admin<Regions>('GET', '/regions'),
			admin<Suggestion[]>('GET', '/regions/suggestions')
		]);
		access = t.access;
		if (t.access !== 'open' || !t.body) return;
		talkgroups = t.body.talkgroups;
		if (g.body) groups = g.body;
		if (r.body) regions = r.body;
		if (s.body) suggestions = s.body;
	}

	onMount(() => {
		void deploymentZone().then((z) => (timeZone = z));
		void load();
	});

	const plural = (x: number, one: string, many = `${one}s`) => `${x.toLocaleString('en-AU')} ${x === 1 ? one : many}`;
	const problemOf = (a: { status: number; body?: unknown }, what: string) =>
		(a.body as AdminError | undefined)?.message ?? `Couldn't ${what} just now. Nothing changed. Try again in a minute.`;
	const preview = (url: string) => `${url}${url.includes('?') ? '&' : '?'}v=${fresh}`;

	// A talkgroup's picture.
	let find = $state('');
	let chosen: TableRow | undefined = $state();
	let picture: Picture | undefined = $state();
	let regionChoice = $state('');
	let tgStatus = $state('');
	let tgProblem = $state('');
	let tgFile: FileList | undefined = $state();
	let busy = $state(false);

	const found = $derived.by(() => {
		const q = find.trim().toLowerCase();
		if (!q) return [];
		return talkgroups.filter((t) => String(t.id).startsWith(q) || t.label.toLowerCase().includes(q) || t.name.toLowerCase().includes(q)).slice(0, 8);
	});

	async function choose(t: TableRow) {
		chosen = t;
		find = '';
		tgStatus = '';
		tgProblem = '';
		regionChoice = t.region ?? '';
		await readPicture();
		await tick();
		document.getElementById('chosen-heading')?.focus();
	}

	async function readPicture() {
		if (!chosen) return;
		const a = await admin<Picture>('GET', `/systems/${chosen.system_id}/talkgroups/${chosen.id}/picture`);
		if (a.access === 'open' && a.body) picture = a.body;
		fresh++;
	}

	function changed(t: TableRow) {
		talkgroups = talkgroups.map((x) => (x.system_id === t.system_id && x.id === t.id ? { ...x, ...t } : x));
		chosen = talkgroups.find((x) => x.system_id === t.system_id && x.id === t.id);
	}

	async function saveRegion(e: SubmitEvent) {
		e.preventDefault();
		if (!chosen) return;
		tgStatus = tgProblem = '';
		busy = true;
		const a = await admin<TableRow | AdminError>('PATCH', `/systems/${chosen.system_id}/talkgroups/${chosen.id}`, { region: regionChoice || null });
		busy = false;
		if (a.status !== 200 || !a.body || 'error' in a.body) {
			tgProblem = problemOf(a, 'save the region');
			return;
		}
		changed(a.body);
		tgStatus = regionChoice ? `${talkgroupWords(chosen!)} is in ${regionChoice}.` : `${talkgroupWords(chosen!)} names no region.`;
		await readPicture();
		void loadSuggestions();
	}

	async function uploadOwn(e: SubmitEvent) {
		e.preventDefault();
		if (!chosen) return;
		tgStatus = tgProblem = '';
		const file = tgFile?.[0];
		if (!file) {
			tgProblem = 'Choose a picture to upload.';
			return;
		}
		busy = true;
		const a = await send<(Upload & { talkgroup: TableRow }) | AdminError>('PUT', `/systems/${chosen.system_id}/talkgroups/${chosen.id}/artwork`, file);
		busy = false;
		if (a.status !== 200 || !a.body || 'error' in a.body) {
			tgProblem = problemOf(a, 'upload the picture');
			return;
		}
		changed(a.body.talkgroup);
		tgStatus = [`Uploaded: kept as a ${a.body.image.size} px square.`, ...a.body.notes].join(' ');
		tgFile = undefined;
		await readPicture();
	}

	async function removeOwn() {
		if (!chosen) return;
		tgStatus = tgProblem = '';
		busy = true;
		const a = await admin<TableRow | AdminError>('DELETE', `/systems/${chosen.system_id}/talkgroups/${chosen.id}/artwork`);
		busy = false;
		if (a.status !== 200 || !a.body || 'error' in a.body) {
			tgProblem = problemOf(a, 'remove the picture');
			return;
		}
		changed(a.body);
		tgStatus = 'Removed its own picture.';
		await readPicture();
	}

	// Agencies' logos.
	let groupFiles: Record<number, FileList | undefined> = $state({});
	let groupStatus = $state('');
	let groupProblem = $state('');

	async function uploadLogo(e: SubmitEvent, g: Label) {
		e.preventDefault();
		groupStatus = groupProblem = '';
		const file = groupFiles[g.id]?.[0];
		if (!file) {
			groupProblem = `Choose a picture for ${g.name}.`;
			return;
		}
		busy = true;
		const a = await send<(Upload & { group: Label }) | AdminError>('PUT', `/groups/${g.id}/artwork`, file);
		busy = false;
		if (a.status !== 200 || !a.body || 'error' in a.body) {
			groupProblem = problemOf(a, `upload ${g.name}'s picture`);
			return;
		}
		const ng = a.body.group;
		groups = groups.map((x) => (x.id === ng.id ? ng : x));
		groupFiles = { ...groupFiles, [g.id]: undefined };
		groupStatus = [`Uploaded ${g.name}'s picture: kept as a ${a.body.image.size} px square.`, ...a.body.notes].join(' ');
		fresh++;
		await readPicture();
	}

	async function removeLogo(g: Label) {
		groupStatus = groupProblem = '';
		const a = await admin<Label | AdminError>('DELETE', `/groups/${g.id}/artwork`);
		if (a.status !== 200 || !a.body || 'error' in a.body) {
			groupProblem = problemOf(a, `remove ${g.name}'s picture`);
			return;
		}
		const ng = a.body;
		groups = groups.map((x) => (x.id === ng.id ? ng : x));
		groupStatus = `Removed ${g.name}'s picture.`;
		await readPicture();
	}

	// Regions.
	let regionFile: FileList | undefined = $state();
	let fileProps: { properties: string[]; features: number } | undefined = $state();
	let nameProperty = $state('');
	let regionStatus = $state('');
	let regionProblem = $state('');
	let credit = $state('');
	let creditStatus = $state('');
	let creditProblem = $state('');
	let askingRemove = $state(false);

	$effect(() => {
		if (regions) credit = regions.credit;
	});

	async function readRegionFile() {
		regionProblem = '';
		fileProps = undefined;
		const f = regionFile?.[0];
		if (!f) return;
		if (f.size > MAX_REGIONS_MB << 20) {
			regionProblem = `That file is over ${MAX_REGIONS_MB} MB.`;
			return;
		}
		fileProps = propertiesOf(await f.text());
		if (!fileProps) {
			regionProblem = "That file isn't a GeoJSON FeatureCollection.";
			return;
		}
		nameProperty = likelyName(fileProps.properties);
	}

	async function uploadRegions(e: SubmitEvent) {
		e.preventDefault();
		regionStatus = regionProblem = '';
		const f = regionFile?.[0];
		if (!f || !fileProps) {
			regionProblem = 'Choose a GeoJSON file of regions.';
			return;
		}
		busy = true;
		const a = await send<RegionsUpload | AdminError>('PUT', `/regions?name_property=${encodeURIComponent(nameProperty)}`, f);
		busy = false;
		if (a.status !== 200 || !a.body || 'error' in a.body) {
			regionProblem = problemOf(a, 'upload the regions');
			return;
		}
		const up = a.body;
		regionStatus = [
			`Uploaded ${plural(up.regions.length, 'region')}, named by ${up.name_property}.`,
			up.skipped ? `${plural(up.skipped, 'feature')} had no outline or name, and ${up.skipped === 1 ? 'was' : 'were'} left out.` : '',
			up.removed.length ? `${plural(up.removed.length, 'region')} the file left out ${up.removed.length === 1 ? 'is' : 'are'} gone: ${up.removed.join(', ')}; ${plural(up.talkgroups_cleared, 'talkgroup')} named ${up.removed.length === 1 ? 'it' : 'them'}, and now ${up.talkgroups_cleared === 1 ? 'names' : 'name'} none.` : ''
		]
			.filter(Boolean)
			.join(' ');
		regionFile = undefined;
		fileProps = undefined;
		await loadRegions();
		await readPicture();
	}

	async function loadRegions() {
		const r = await admin<Regions>('GET', '/regions');
		if (r.body) regions = r.body;
		fresh++;
		await loadSuggestions();
	}

	async function loadSuggestions() {
		const s = await admin<Suggestion[]>('GET', '/regions/suggestions');
		if (s.body) suggestions = s.body;
	}

	async function saveCredit(e: SubmitEvent) {
		e.preventDefault();
		creditStatus = creditProblem = '';
		const a = await admin<Regions | AdminError>('PATCH', '/regions', { credit: credit.trim() });
		if (a.status !== 200 || !a.body || 'error' in a.body) {
			creditProblem = problemOf(a, 'save the credit');
			return;
		}
		regions = a.body;
		creditStatus = credit.trim() ? 'Saved the credit.' : 'Saved: the maps show no credit.';
	}

	async function removeRegions() {
		const a = await admin<RegionsUpload | AdminError>('DELETE', '/regions');
		askingRemove = false;
		if (a.status !== 200 || !a.body || 'error' in a.body) {
			regionProblem = problemOf(a, 'remove the regions');
			return;
		}
		regionStatus = `Removed every region; ${plural(a.body.talkgroups_cleared, 'talkgroup')} named one, and now name none.`;
		await loadRegions();
		await readPicture();
	}

	// Suggested regions: one talkgroup at a time.
	let suggestStatus = $state('');
	let suggestProblem = $state('');

	async function useSuggestion(s: Suggestion) {
		suggestStatus = suggestProblem = '';
		const a = await admin<TableRow | AdminError>('PATCH', `/systems/${s.system_id}/talkgroups/${s.talkgroup_id}`, { region: s.region });
		if (a.status !== 200 || !a.body || 'error' in a.body) {
			suggestProblem = problemOf(a, 'set the region');
			return;
		}
		changed(a.body);
		suggestions = suggestions.filter((x) => !(x.system_id === s.system_id && x.talkgroup_id === s.talkgroup_id));
		suggestStatus = `${talkgroupWords({ id: s.talkgroup_id, label: s.label, name: s.name })} is in ${s.region}.`;
		if (chosen && chosen.system_id === s.system_id && chosen.id === s.talkgroup_id) {
			regionChoice = s.region;
			await readPicture();
		}
	}

	const kindWords: Record<Picture['kind'], string> = {
		talkgroup: 'its own picture',
		region: "its region's map",
		group: "its agency's logo",
		initials: "its agency's initials"
	};
</script>

{#snippet card(src: string | undefined, title: string, subtitle: string)}
	<!-- The car's media card, as Android Auto draws a music app's: the picture full-bleed, the title and subtitle over its foot. -->
	<figure class="car">
		<div class="car-art">
			{#if src}<img src={src} alt="" />{/if}
		</div>
		<figcaption class="car-text"><span class="car-title">{title}</span><span class="car-sub">{subtitle}</span></figcaption>
	</figure>
{/snippet}

<AdminPage title="Artwork" {access}>
	<p class="lede">
		A picture for each call: on the phone's media card, where Android Auto shows it behind the title as it does a song's album art, and small beside the name on the Listen page.
	</p>
	<div class="guide" id="picture-guide">
		<p><strong>The ideal picture</strong></p>
		<ul>
			<li>Square, at least {IDEAL_SIDE} × {IDEAL_SIDE} px. Phones and cars crop pictures to a square; any other shape is centred on a clear square.</li>
			<li>For a logo, a PNG or SVG with a clear background, so it sits well in the light and the dark.</li>
			<li>
				Any PNG, JPEG, WebP or SVG up to {MAX_UPLOAD_MB} MB is taken and kept at most {MAX_SIDE} px a side. An SVG is drawn to a PNG: text and effects in it may not show, so check the preview.
			</li>
			<li>A logo is its owner's trademark: use one only where you may. Pictures stay on this server.</li>
		</ul>
		<p>Which picture a call gets: the talkgroup's own; else its region's map; else its agency's (its first group with one) logo; else a tile of its agency's initials on its colour.</p>
	</div>

	<h2>A talkgroup's picture</h2>
	<div class="field find">
		<label for="find-talkgroup">Find a talkgroup</label>
		<input id="find-talkgroup" type="search" autocomplete="off" bind:value={find} aria-describedby="find-hint" />
		<p class="field-hint" id="find-hint">By its number, label or name; hidden and ignored ones too.</p>
	</div>
	{#if found.length}
		<ul class="found" aria-label="Talkgroups found">
			{#each found as t (`${t.system_id}.${t.id}`)}
				<li><button type="button" class="ghost" onclick={() => choose(t)}>{talkgroupWords(t)}</button></li>
			{/each}
		</ul>
	{:else if find.trim()}
		<p class="meta" role="status">No talkgroup has that number, label or name.</p>
	{/if}

	{#if chosen && picture}
		<section class="chosen" aria-labelledby="chosen-heading">
			<h3 id="chosen-heading" tabindex="-1">{talkgroupWords(chosen)}</h3>
			<div class="chosen-body">
				<div class="previews">
					{@render card(preview(picture.dark_url), chosen.name || chosen.label || String(chosen.id), chosen.groups[0] ?? '')}
					<p class="meta">The car's card, dark as a car's screen is. On the Listen page, in this theme:</p>
					<div class="small-art">
						<img src={preview(theme.dark ? picture.dark_url : picture.url)} alt={picture.alt} />
					</div>
				</div>
				<div class="controls">
					<p class="from"><strong>Showing {kindWords[picture.kind]}.</strong> {picture.from}</p>
					{#if picture.credit}<p class="meta">Credit shown with it: {picture.credit}</p>{/if}
					<form class="row-form" novalidate onsubmit={saveRegion}>
						<div class="field">
							<label for="region-choice">Region</label>
							<select id="region-choice" bind:value={regionChoice} aria-describedby="region-hint">
								<option value="">None</option>
								{#each regions?.regions ?? [] as r (r.name)}<option value={r.name}>{r.name}</option>{/each}
							</select>
							<p class="field-hint" id="region-hint">
								{regions?.regions.length ? 'Its map shows when it has no picture of its own.' : 'Upload the regions below first.'}
							</p>
						</div>
						<button type="submit" disabled={busy}>Save the region</button>
					</form>
					<form class="row-form" novalidate onsubmit={uploadOwn}>
						<div class="field">
							<label for="own-file">A picture of its own</label>
							<input id="own-file" type="file" accept={PICTURE_TYPES} bind:files={tgFile} aria-describedby="own-hint picture-guide" />
							<p class="field-hint" id="own-hint">Beats its region's map and its agency's logo.</p>
						</div>
						<button type="submit" disabled={busy}>Upload</button>
					</form>
					{#if chosen.artwork}
						<p><button type="button" class="secondary" disabled={busy} onclick={removeOwn}>Remove its own picture</button></p>
					{/if}
					{#if tgProblem}<p class="field-error" role="alert">{tgProblem}</p>{/if}
					<p class="status" role="status">{tgStatus}</p>
				</div>
			</div>
		</section>
	{/if}

	<h2>Agencies' logos</h2>
	<p class="meta section-hint">A group's picture shows for its talkgroups that have no picture or region of their own.</p>
	{#if groups.length}
		<ul class="groups">
			{#each groups as g (g.id)}
				<li>
					<div class="thumb">
						{#if g.artwork}<img src={preview(`/api/v1/admin/groups/${g.id}/artwork`)} alt="{g.name}'s picture" />{:else}<span class="none">No picture</span>{/if}
					</div>
					<form class="group-form" novalidate onsubmit={(e) => uploadLogo(e, g)}>
						<label for="group-file-{g.id}">{g.name}</label>
						<input id="group-file-{g.id}" type="file" accept={PICTURE_TYPES} bind:files={groupFiles[g.id]} aria-describedby="picture-guide" />
						<span class="group-buttons">
							<button type="submit" disabled={busy} aria-label="Upload {g.name}'s picture">Upload</button>
							{#if g.artwork}<button type="button" class="secondary" onclick={() => removeLogo(g)} aria-label="Remove {g.name}'s picture">Remove</button>{/if}
						</span>
					</form>
				</li>
			{/each}
		</ul>
	{:else}
		<p class="meta">No groups yet: they're made on the Systems page, or by naming them on a talkgroup.</p>
	{/if}
	{#if groupProblem}<p class="field-error" role="alert">{groupProblem}</p>{/if}
	<p class="status" role="status">{groupStatus}</p>

	<h2>Regions</h2>
	<p class="section-hint">
		Upload a GeoJSON file of regions, such as a fire service's districts from your state's open data. The server draws each region's map in the app's colours, zoomed out to show the land around it: its neighbours, and the border or coast.
		{#if regions?.regions.length}
			{plural(regions.regions.length, 'region')} now{regions.updated_at ? `, since ${whenOf(regions.updated_at, timeZone)}` : ''}.
		{:else}
			No regions yet.
		{/if}
	</p>
	<form class="regions-form" novalidate onsubmit={uploadRegions}>
		<div class="field">
			<label for="regions-file">GeoJSON file</label>
			<input id="regions-file" type="file" accept=".geojson,.json,application/geo+json,application/json" bind:files={regionFile} onchange={readRegionFile} aria-describedby="regions-hint" />
			<p class="field-hint" id="regions-hint">
				A FeatureCollection in longitude and latitude (WGS 84), up to {MAX_REGIONS_MB} MB. It takes the place of the regions there are; talkgroups keep regions of the same name.
			</p>
		</div>
		{#if fileProps}
			<div class="field">
				<label for="name-property">Name each region by</label>
				<select id="name-property" bind:value={nameProperty} aria-describedby="name-property-hint">
					{#each fileProps.properties as p (p)}<option value={p}>{p}</option>{/each}
				</select>
				<p class="field-hint" id="name-property-hint">The property of its {plural(fileProps.features, 'feature')} that holds each region's name.</p>
			</div>
		{/if}
		<button type="submit" disabled={busy || !fileProps}>Upload the regions</button>
	</form>
	{#if regionProblem}<p class="field-error" role="alert">{regionProblem}</p>{/if}
	<p class="status" role="status">{regionStatus}</p>

	<form class="regions-form" novalidate onsubmit={saveCredit}>
		<div class="field">
			<label for="credit">The data's credit</label>
			<input id="credit" type="text" maxlength="300" autocomplete="off" bind:value={credit} aria-describedby="credit-hint" />
			<p class="field-hint" id="credit-hint">Shown wherever a map is, as the data's licence asks: for example "Map data © State of Example, CC BY 4.0".</p>
		</div>
		<button type="submit">Save the credit</button>
	</form>
	{#if creditProblem}<p class="field-error" role="alert">{creditProblem}</p>{/if}
	<p class="status" role="status">{creditStatus}</p>

	{#if regions?.regions.length}
		<ul class="maps" aria-label="Regions' maps">
			{#each regions.regions as r (r.name)}
				<li>
					<img src={preview(theme.dark ? r.dark_url : r.url)} alt="Map of {r.name}" loading="lazy" />
					<span class="map-name">{r.name}</span>
					<span class="meta">{plural(r.talkgroups, 'talkgroup')}</span>
				</li>
			{/each}
		</ul>
		<p><button type="button" class="secondary" onclick={() => (askingRemove = true)}>Remove every region</button></p>
		{#if askingRemove}
			<Confirm title="Remove every region?" confirmLabel="Remove the regions" level={3} onconfirm={removeRegions} oncancel={() => (askingRemove = false)}>
				<p>Talkgroups that name one will name none, and show their agency's logo or initials instead.</p>
			</Confirm>
		{/if}
	{/if}

	<h2>Suggested regions</h2>
	{#if suggestions.length}
		<p class="section-hint">From talkgroups' labels and names, for talkgroups that name no region. Once a region is set on some talkgroups, regions sharing its first word are suggested only for talkgroups in their groups, so an agency with no maps gets none. None is used until you say.</p>
		<ul class="suggestions">
			{#each suggestions as s (`${s.system_id}.${s.talkgroup_id}`)}
				<li>
					<span class="s-what">{talkgroupWords({ id: s.talkgroup_id, label: s.label, name: s.name })} <span class="meta">({s.why})</span></span>
					<button type="button" onclick={() => useSuggestion(s)} aria-label="Use {s.region} for {talkgroupWords({ id: s.talkgroup_id, label: s.label, name: s.name })}">Use {s.region}</button>
				</li>
			{/each}
		</ul>
	{:else}
		<p class="meta section-hint">{regions?.regions.length ? 'None: every talkgroup whose name suggests a region names one.' : 'Upload the regions first.'}</p>
	{/if}
	{#if suggestProblem}<p class="field-error" role="alert">{suggestProblem}</p>{/if}
	<p class="status" role="status">{suggestStatus}</p>
	{#if access === 'open' && !talkgroups.length}
		<Banner><p>No talkgroups yet.</p></Banner>
	{/if}
</AdminPage>

<style>
	.lede,
	.guide,
	.section-hint,
	.regions-form,
	.find {
		max-width: var(--measure);
	}
	.guide {
		padding: var(--space-sm) var(--space-md);
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius);
		background: var(--surface);
	}
	.guide ul {
		margin: 0 0 var(--space-sm);
		padding-left: var(--space-lg);
	}
	.guide p {
		margin: var(--space-2xs) 0;
	}
	.meta {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.found,
	.groups,
	.maps,
	.suggestions {
		margin: 0 0 var(--space-md);
		padding: 0;
		list-style: none;
	}
	.found {
		max-width: var(--measure);
	}
	.found button {
		width: 100%;
		justify-content: flex-start;
		min-height: var(--target);
		font-weight: var(--weight-normal);
	}
	.chosen {
		max-width: var(--measure);
		margin: var(--space-md) 0 var(--space-xl);
	}
	.chosen h3:focus {
		outline: none;
	}
	.chosen-body {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
		gap: var(--space-lg);
	}
	@media (max-width: 47.99rem) {
		.chosen-body {
			grid-template-columns: minmax(0, 1fr);
		}
	}
	/* The car's card: the picture full-bleed, the words on a scrim at its
	   foot, in the car's own white (ArchiveUx's icon tile, white in every
	   theme). */
	.car {
		position: relative;
		margin: 0;
		aspect-ratio: 1;
		overflow: hidden;
		border-radius: var(--radius);
		background: var(--scrim);
	}
	.car-art,
	.car-art img {
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	.car-text {
		position: absolute;
		inset: auto 0 0 0;
		display: grid;
		gap: var(--space-3xs);
		padding: var(--space-lg) var(--space-md) var(--space-md);
		background: linear-gradient(transparent, var(--scrim) 40%);
		color: var(--icon-tile);
	}
	.car-title {
		font-size: var(--text-lg);
		font-weight: var(--weight-strong);
	}
	.car-sub {
		font-size: var(--text-sm);
	}
	.small-art,
	.thumb {
		width: var(--target);
		height: var(--target);
		overflow: hidden;
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius-small);
		background: var(--surface-2);
	}
	.small-art img,
	.thumb img {
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	.controls .from {
		margin-top: 0;
	}
	.row-form,
	.regions-form {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-end;
		gap: var(--space-sm);
		margin-bottom: var(--space-md);
	}
	.row-form .field,
	.regions-form .field {
		flex: 1 1 auto;
		margin: 0;
	}
	.groups li {
		display: flex;
		align-items: center;
		gap: var(--space-md);
		padding: var(--space-xs) 0;
		border-bottom: var(--border-width) solid var(--border);
		max-width: var(--measure);
	}
	.group-form {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-xs) var(--space-sm);
		min-width: 0;
		flex: 1 1 auto;
	}
	.group-form label {
		flex: 1 0 100%;
		font-weight: var(--weight-strong);
	}
	.group-form input {
		flex: 1 1 auto;
		min-width: 0;
	}
	.group-buttons {
		display: flex;
		gap: var(--space-xs);
	}
	.none {
		display: grid;
		place-items: center;
		height: 100%;
		color: var(--muted);
		font-size: var(--text-xxs);
		text-align: center;
	}
	.maps {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(var(--field-narrow), 1fr));
		gap: var(--space-md);
	}
	.maps li {
		display: grid;
		gap: var(--space-3xs);
	}
	.maps img {
		display: block;
		width: 100%;
		aspect-ratio: 1;
		border: var(--border-width) solid var(--border);
		border-radius: var(--radius-small);
	}
	.map-name {
		font-weight: var(--weight-strong);
	}
	.suggestions li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-xs) var(--space-md);
		padding: var(--space-xs) 0;
		border-bottom: var(--border-width) solid var(--border);
		max-width: var(--measure);
	}
	.s-what {
		min-width: 0;
	}
	.status {
		margin: var(--space-xs) 0 var(--space-lg);
	}
	.status:empty {
		display: none;
	}
</style>
