<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<script lang="ts">
	import Check from './Check.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import Avatar from './Avatar.svelte';
	import Menu, { folderItems, type MenuItem } from './Menu.svelte';
	import RenamePerson from './RenamePerson.svelte';
	import Dialog from './Dialog.svelte';
	import PrimaryButton from './PrimaryButton.svelte';
	import SecondaryButton from './SecondaryButton.svelte';
	import { albumActions, albums, deleteAlbum, droppable, keepName, newAlbum, rename } from '#lib/albums.svelte.js';
	import { folderActions } from '#lib/folders.js';
	import { folderAt, folderPath } from '#lib/places.js';
	import { ejectCard, folderOf, type Card, type ImportNow } from '#lib/api.js';
	import { app, cards as cardList, lookCards, say, watchCards } from '#lib/app.svelte.js';
	import { Opener } from '#lib/menu.svelte.js';
	import { blend, reveal, swap } from '#lib/motion.js';
	import { text } from '#lib/strings.js';
	import { FOLD, albumGroups, samePlace, type Place, type Sidebar } from '#lib/library.js';

	let {
		data,
		place,
		rail = false,
		onplace,
		ontoggle,
		onexpand
	}: {
		data: Sidebar;
		place: Place;
		/** Only the rows that have an icon, as a 56px column. */
		rail?: boolean;
		onplace?: (p: Place) => void;
		ontoggle?: (profile: string) => void;
		/** A click anywhere on the rail opens the full sidebar instead. */
		onexpand?: () => void;
	} = $props();

	// K4: the cards in now; a click on one opens the import, ⏏ ejects it.
	// One that would not eject says so on its row until it goes.
	const cards = $derived(cardList.list);
	onMount(watchCards);
	let stuck = $state<string | null>(null);
	// Taken out by hand meanwhile: put back later, it is not said stuck.
	$effect(() => {
		if (stuck && !cards.some((c) => c.path === stuck)) stuck = null;
	});
	async function eject(c: Card) {
		stuck = null;
		await ejectCard(c.path).then(() => say(text.ejected(c.name)), () => (stuck = c.path));
		await lookCards();
	}

	let allPeople = $state(false);
	let allYears = $state(false);

	// Right-click on a person, a year or an album: open its folder, or copy
	// where it is; a person is renamed there too (Y1).
	const opener = new Opener<{ path: string; key: string }>();
	// where: of no folder, an album no import made: none to open.
	function context(e: MouseEvent, key: string, where: { profile?: string; account?: string; year?: string; album?: string; noDate?: boolean } | null) {
		if (rail) return;
		opener.open(e, async () => ({ path: where ? (await folderOf(where)).path : '', key }));
	}
	let renaming = $state<string | null>(null);
	function items(key: string, path: string): MenuItem[] {
		// An album's: Rename and Delete (AL6), an import's folder between them.
		if (key.startsWith('al:')) return albumActions(key.slice(3), path ? folderItems(path) : []);
		// A phone's folder's: Show in All photos (PF2b).
		if (key.startsWith('pf:')) {
			const f = folderAt(key.slice(3));
			return folderActions(f.phone, f.id);
		}
		const profile = key.startsWith('p:') ? key.slice(2) : null;
		const rename: MenuItem[] = profile ? [{ icon: 'pencil', label: text.renameMenu, run: () => { renaming = profile; } }] : [];
		return [...rename, ...folderItems(path)];
	}
	const years = $derived(allYears ? data.years : data.years.slice(0, FOLD.years));
	let folded = $state<Record<string, boolean>>({});
	let allAlbums = $state<Record<string, boolean>>({});

	const many = $derived(data.people.length > 1);
	const people = $derived(allPeople ? data.people : data.people.slice(0, FOLD.people));
	const groups = $derived(albumGroups(data.albums, data.accounts));
	// The album being renamed is shown, however far down its group it is.
	const naming = $derived(albums.naming?.id ?? null);
	const shownIn = (g: { albums: { id: string }[] }) => g.albums.findIndex((a) => a.id === naming) >= FOLD.albums;
	// A name's field: on the row's own shape, the name selected (AL1, AL7).
	// Return keeps it, so does a click elsewhere, not another window; Esc drops it.
	// Its keys are its own.
	function named(input: HTMLInputElement) {
		input.focus();
		input.select();
	}
	function nameKey(e: KeyboardEvent & { currentTarget: HTMLInputElement }) {
		e.stopPropagation();
		if (e.key === 'Enter') keepName(e.currentTarget.value);
		else if (e.key === 'Escape') albums.naming = null;
	}
	async function removeAlbum(id: string) {
		try {
			await deleteAlbum(id);
		} catch {
			return say(text.markFailed);
		}
		if (is({ kind: 'album', id })) go({ kind: 'all' });
	}
	// A name asked for while the sidebar is a rail: it opens, the field in it.
	$effect(() => {
		if (albums.naming && rail) onexpand?.();
	});
	const is = (p: Place) => samePlace(p, place);
	// On the rail a row opens the sidebar and its page; a person only opens
	// the sidebar, where their checkbox is.
	const go = (p: Place) => {
		if (rail) onexpand?.();
		onplace?.(p);
	};
	const toggle = (id: string) => (rail ? onexpand?.() : many && ontoggle?.(id));
</script>

<!-- An import left for another page: the way back to its screen. -->
{#snippet importing(im: ImportNow)}
	{@const label = { reading: text.importReading, importing: text.importBringing, waiting: text.importWaitingFor, ready: text.importReady }[im.doing](im.name)}
	{@const going = im.of > 0 && (im.doing === 'reading' || im.doing === 'importing')}
	<button class="work back" in:reveal out:reveal={{ leaving: true }} title={label} onclick={() => goto('/import')}>
		<span class="label"><span class="name">{label}</span>{#if going}<i>{text.ofTotal(im.n, im.of)}</i>{/if}<Icon name="chevron-right" size={12} /></span>
		{#if going}<span class="progress"><b style:width="{(im.n / im.of) * 100}%"></b></span>{/if}
	</button>
{/snippet}
{#snippet work(label: string, far: { done: number; of: number })}
	<div class="work" in:reveal out:reveal={{ leaving: true }} role="progressbar" aria-label={label} aria-valuemin={0} aria-valuenow={far.done} aria-valuemax={far.of} title={rail ? label : undefined}>
		<span class="label">{label}<i>{text.ofTotal(far.done, far.of)}</i></span>
		<div class="progress"><b style:width="{(far.done / far.of) * 100}%"></b></div>
	</div>
{/snippet}

<nav class:rail>
	<div class="scroll">
		<!-- A section with nothing in it is not there, nor is its line. -->
		{#if data.people.length > 0}
		<div class="group">
			{#each people as person (person.id)}
				<button
					class="row"
					title={rail ? person.name : undefined}
					aria-pressed={many ? person.shown : undefined}
					aria-label={many ? text.showPerson(person.name) : person.name}
					onclick={() => toggle(person.id)}
					oncontextmenu={(e) => context(e, 'p:' + person.id, { profile: person.id })}
					class:target={opener.menu?.key === 'p:' + person.id}
				>
					<span class="lead"><Avatar account={person} index={person.index} /></span>
					<span class="label">{person.name}</span>
					{#if many}
						<span class="shown"><Check on={person.shown} /></span>
					{/if}
				</button>
			{/each}
			{#if data.people.length > FOLD.people && !rail}
				<button class="row more" onclick={() => (allPeople = !allPeople)}>
					<span class="lead"><Icon name="chevron-down" size={16} /></span>
					<span class="label">{allPeople ? text.fewer : text.more(data.people.length - FOLD.people)}</span>
				</button>
			{/if}
		</div>
		<hr />
		{/if}

		{#if cards.length > 0 && !rail}
			<div class="group">
				<h2>{text.cards}</h2>
				{#each cards as c (c.path)}
					<div class="row card">
						<button class="open" onclick={() => goto('/import')}>
							<span class="lead"><Icon name="sd-card" size={20} /></span>
							<span class="label">{c.name}{#if stuck === c.path}<small>{text.ejectFailed}</small>{/if}</span>
						</button>
						<button class="eject" aria-label={text.ejectCard(c.name)} title={text.ejectCard(c.name)} onclick={() => eject(c)}
							><Icon name="eject" size={16} /></button
						>
					</div>
				{/each}
			</div>
			<hr />
		{/if}

		{#if !rail}
			<div class="group">
				<button class="row" class:selected={is({ kind: 'all' })} onclick={() => go({ kind: 'all' })}>
					<span class="lead"><Icon name="images" size={20} /></span>
					<span class="label">{text.allPhotos}</span>
					<!-- None counted is no number: a library whose disk does not answer is not empty. -->
					{#if data.total > 0}<span class="count">{data.total.toLocaleString('en')}</span>{/if}
				</button>
				{#if data.favorites > 0 || is({ kind: 'favorites' })}
					<button in:reveal out:reveal={{ leaving: true }} class="row" class:selected={is({ kind: 'favorites' })} onclick={() => go({ kind: 'favorites' })}>
						<span class="lead"><Icon name="heart" size={20} /></span>
						<span class="label">{text.favorites}</span>
						{#if data.favorites > 0}<span class="count">{data.favorites.toLocaleString('en')}</span>{/if}
					</button>
				{/if}
				{#if data.videos > 0 || is({ kind: 'videos' })}
					<button in:reveal out:reveal={{ leaving: true }} class="row" class:selected={is({ kind: 'videos' })} onclick={() => go({ kind: 'videos' })}>
						<span class="lead"><Icon name="camera-video" size={20} /></span>
						<span class="label">{text.videos}</span>
						{#if data.videos > 0}<span class="count">{data.videos.toLocaleString('en')}</span>{/if}
					</button>
				{/if}
			</div>

			{#if data.years.length + data.missing > 0}
			<hr />
			<div class="group">
				<h2>{text.years}</h2>
				{#each years as year (year.label)}
					<button
						class="row"
						class:selected={is({ kind: 'year', label: year.label })}
						class:target={opener.menu?.key === 'y:' + year.label}
						onclick={() => go({ kind: 'year', label: year.label })}
						oncontextmenu={(e) =>
							context(e, 'y:' + year.label, year.label === text.noDate ? { noDate: true } : { year: year.label })}
					>
						<span class="label">{year.label}</span>
						<span class="count">{year.count.toLocaleString('en')}</span>
						{#if year.state === 'arriving'}
							<span class="state arriving"><Icon name="hourglass-split" size={16} /></span>
						{/if}
					</button>
				{/each}
				{#if data.years.length > FOLD.years}
					<button class="row folded" onclick={() => (allYears = !allYears)}>
						<span class="label">{allYears ? text.fewer : text.more(data.years.length - FOLD.years)}</span>
						<span class="count">—</span>
					</button>
				{/if}
				{#if data.missing > 0}
					<button class="row" class:selected={is({ kind: 'missing' })} onclick={() => go({ kind: 'missing' })}>
						<span class="label">{text.notOnDisk}</span>
						<span class="count">{data.missing.toLocaleString('en')}</span>
					</button>
				{/if}
			</div>
			{/if}

			{#if data.total + data.albums.length + data.folders.length > 0 || albums.naming}
			<hr />
			<div class="group">
				<div class="albumhead">
					<h2>{text.albums}</h2>
					<button class="add" aria-label={text.newAlbum} title={text.newAlbum} onclick={() => newAlbum()}><Icon name="plus-lg" size={14} /></button>
				</div>
				{#if albums.naming?.id === '' && groups[0]?.account !== null}{@render field(text.newAlbum, true)}{/if}
					{#each groups as g (g.account?.id ?? '')}
						{@const key = g.account?.id ?? ''}
						{@const open = !folded[key] || shownIn(g)}
						{@const list = allAlbums[key] || shownIn(g) ? g.albums : g.albums.slice(0, FOLD.albums)}
						{#if g.account}
							<button
								class="owner"
								aria-expanded={open}
								onclick={() => (folded[key] = open)}
							>
								{#if open}<Icon name="chevron-down" size={12} />{:else}<Icon name="chevron-right" size={12} />{/if}
								{g.account.name}
							</button>
						{/if}
						{#if open}
							{#each list as album (album.id)}
								<!-- Coming and going it opens and closes (AL1, AL4c); renamed, it turns into the field at once (AL7). -->
								<div class="slot" in:reveal out:reveal>
								{#if naming === album.id}
									{@render field(album.name, false)}
								{:else}
								<button
									class="row"
									class:indent={!!g.account}
									class:selected={is({ kind: 'album', id: album.id })}
									class:target={opener.menu?.key === 'al:' + album.id}
									title={album.name}
									onclick={() => go({ kind: 'album', id: album.id })}
									use:droppable={album.id}
									ondblclick={() => rename(album.id)}
									onkeydown={(e) => e.key === 'F2' && (e.preventDefault(), rename(album.id))}
									oncontextmenu={(e) => context(e, 'al:' + album.id, album.folder ? { account: album.account, album: album.folder } : null)}
								>
									<!-- A name or a count changed here or on a phone cross-fades (AL4g, AL5). -->
									<span class="label stack">{#key album.name}<span in:swap out:swap>{album.name}</span>{/key}</span>
									<span class="count stack">{#key album.count}<span in:blend out:blend>{album.count.toLocaleString('en')}</span>{/key}</span>
								</button>
								{/if}
								</div>
							{/each}
							{#if !g.account && albums.naming?.id === ''}{@render field(text.newAlbum, true)}{/if}
							{#if g.albums.length > FOLD.albums && !allAlbums[key]}
								<button
									class="row more"
									class:indent={!!g.account}
									onclick={() => (allAlbums[key] = true)}
								>
									<span class="label">{text.more(g.albums.length - FOLD.albums)}</span>
								</button>
							{/if}
						{/if}
					{/each}
				<!-- PF1: each phone's folders under its name; one hidden on the phone has the closed eye, fading in and out. -->
				{#each data.folders as p (p.phone)}
					<h3 in:reveal out:reveal>{p.name}</h3>
					{#each p.folders as f (f.id)}
						{@const key = 'pf:' + folderPath(p.phone, f.id)}
						<!-- Made, gone or renamed on the phone, a row opens, closes or cross-fades as an album's. -->
						<div class="slot" in:reveal out:reveal>
						<button
							class="row"
							class:selected={is({ kind: 'folder', phone: p.phone, id: f.id })}
							class:target={opener.menu?.key === key}
							title={f.name}
							onclick={() => go({ kind: 'folder', phone: p.phone, id: f.id })}
							oncontextmenu={(e) => context(e, key, null)}
						>
							<span class="label folder">
								<span class="stack">{#key f.name}<span in:swap out:swap>{f.name}</span>{/key}</span>
								{#if f.hidden}<span class="eye" title={text.hiddenFromAllPhotos} in:blend out:blend><Icon name="eye-slash" size={12} /></span>{/if}
							</span>
							<span class="count stack">{#key f.count}<span in:blend out:blend>{f.count.toLocaleString('en')}</span>{/key}</span>
						</button>
						</div>
					{/each}
				{/each}
			</div>
			{/if}
		{/if}
	</div>

	<div class="pinned">
		{#if app.importing && app.importScreen !== 'open' && (app.importing.doing !== 'ready' || app.importScreen === 'left')}{@render importing(app.importing)}{/if}
		<!-- U2: a phone backing up, the same line, its name and its count. -->
		{#each app.backups.filter((b) => !b.state) as b (b.id)}{@render work(b.name, b)}{/each}
		<!-- U1: work in the background, quiet, on every page. -->
		{#if app.thumbs}{@render work(text.thumbnails, app.thumbs)}{/if}
		{#if app.developingLine}{@render work(text.developing, app.developingLine)}{/if}
		<button
			class="row"
			class:selected={is({ kind: 'phones' })}
			title={rail ? text.phones : undefined}
			onclick={() => go({ kind: 'phones' })}
		>
			<span class="lead"><Icon name="phone" size={20} /></span>
			<span class="label">{text.phones}</span>
		</button>
		<button
			class="row"
			class:selected={is({ kind: 'archive' })}
			title={rail ? text.archive : undefined}
			onclick={() => go({ kind: 'archive' })}
		>
			<span class="lead"><Icon name="archive" size={20} /></span>
			<span class="label">{text.archive}</span>
			{#if data.archived > 0}<span class="count">{data.archived.toLocaleString('en')}</span>{/if}
		</button>
		<button
			class="row"
			class:selected={is({ kind: 'trash' })}
			title={rail ? text.trash : undefined}
			onclick={() => go({ kind: 'trash' })}
		>
			<span class="lead"><Icon name="trash" size={20} /></span>
			<span class="label">{text.trash}</span>
			{#if data.trashed > 0}<span class="count">{data.trashed.toLocaleString('en')}</span>{/if}
		</button>
		<button
			class="row"
			class:selected={is({ kind: 'imports' }) || place.kind === 'import'}
			title={rail ? text.imports : undefined}
			onclick={() => go({ kind: 'imports' })}
		>
			<span class="lead"><Icon name="box-arrow-in-down" size={20} /></span>
			<span class="label">{text.imports}</span>
		</button>
		<button
			class="row"
			class:selected={is({ kind: 'settings' })}
			title={rail ? text.settings : undefined}
			onclick={() => go({ kind: 'settings' })}
		>
			<span class="lead"><Icon name="gear" size={20} /></span>
			<span class="label">{text.settings}</span>
		</button>
	</div>
</nav>

{#if opener.menu}<Menu items={items(opener.menu.key, opener.menu.path)} anchor={opener.menu.anchor} grow={opener.menu.key.startsWith('al:') || opener.menu.key.startsWith('pf:')} onclose={opener.close} />{/if}
{#if renaming}<RenamePerson profile={renaming} onclose={() => (renaming = null)} />{/if}
{#if albums.deleting}
	<!-- AL4c, AL4d: asked first, Cancel the default; the second line only when a phone has it. -->
	{@const d = albums.deleting}
	<Dialog title={text.deleteAlbumAsk(d.album.name)} oncancel={() => (albums.deleting = null)}>
		<p class="lead">{d.phone ? text.deleteAlbumPhoneLead : text.deleteAlbumLead}</p>
		{#snippet actions()}
			<SecondaryButton onclick={() => (albums.deleting = null)}>{text.cancel}</SecondaryButton>
			<PrimaryButton danger onclick={() => removeAlbum(d.album.id)}>{text.deleteAlbum}</PrimaryButton>
		{/snippet}
	</Dialog>
{/if}

{#snippet field(value: string, slide: boolean)}
	<input class="field name" in:reveal={{ still: !slide }} aria-label={text.albumName} {value} use:named onkeydown={nameKey} onblur={(e) => document.hasFocus() && keepName(e.currentTarget.value)} />
{/snippet}

<style>
	nav {
		width: var(--size-panel);
		height: 100%;
		flex-shrink: 0;
		display: flex;
		flex-direction: column;
		background: var(--soft);
		border-right: 1px solid var(--line);
	}
	.scroll {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		padding: 8px;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	/* The column scrolls rather than squeeze: without this a long list
	   shrinks the 1px lines to nothing. */
	.scroll > * {
		flex-shrink: 0;
	}
	.group {
		display: flex;
		flex-direction: column;
		gap: 4px;
	}
	hr {
		border: 0;
		height: 1px;
		margin: 0 12px;
		background: var(--line);
	}
	h2,
	.owner {
		padding: 0 12px 4px;
		font-size: var(--text-subheadline);
		font-weight: 600;
		letter-spacing: 0.8px;
		color: var(--faint);
	}
	.owner {
		height: 24px;
		padding-bottom: 0;
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: var(--text-footnote);
		text-transform: uppercase;
	}
	.row {
		height: 36px;
		flex-shrink: 0;
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 0 12px;
		border-radius: 999px;
		text-align: left;
		color: var(--text);
		font-size: var(--text-body);
	}
	/* A card: its name opens the import, ⏏ at the end ejects it. */
	.row.card {
		gap: 4px;
		padding-right: 6px;
	}
	.card .open {
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: center;
		gap: 12px;
		text-align: left;
	}
	.eject {
		width: 24px;
		height: 24px;
		display: grid;
		place-items: center;
		border-radius: 6px;
		color: var(--muted);
	}
	.eject:hover {
		background: var(--line);
		color: var(--fg);
	}
	.row:has(.lead) {
		padding-left: 8px;
	}
	.row:hover {
		background: var(--surface);
	}
	.row.selected {
		background: var(--line);
		color: var(--fg);
		font-weight: 600;
	}
	/* A row right-clicked, or photos dragged over it (AL1b). */
	.row.target,
	.row:global(.drop) {
		background: var(--accent-soft);
	}
	.row.folded,
	.row.folded .count {
		color: var(--faint);
	}
	/* ALBUMS and its +, which makes one (AL1). */
	.albumhead {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}
	.add {
		width: var(--size-control-sm);
		height: var(--size-control-sm);
		margin: calc(-1 * var(--space-4)) var(--space-4) 0 0;
		display: grid;
		place-items: center;
		border-radius: var(--radius-6);
		color: var(--muted);
	}
	.add:hover {
		background: var(--surface);
		color: var(--fg);
	}
	/* A phone's name over its folders, a step below ALBUMS (PF1). */
	h3 {
		margin: 0;
		padding: var(--space-12) var(--space-12) var(--space-4);
		font-size: var(--text-subheadline);
		font-weight: var(--weight-semibold);
		color: var(--muted);
	}
	.folder {
		display: flex;
		align-items: center;
		gap: var(--space-6);
		min-width: 0;
	}
	.folder > span:first-child {
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.eye {
		display: grid;
		flex-shrink: 0;
		color: var(--muted);
	}
	.selected .eye {
		color: var(--text);
	}
	/* Two names or counts in one place while one gives way to the other. */
	.stack {
		display: grid;
	}
	.stack > span {
		grid-area: 1 / 1;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.slot {
		display: flex;
		flex-direction: column;
	}
	/* A row being named: a field on the row's shape, the name selected. */
	.name {
		flex-shrink: 0;
		margin: calc((var(--size-sidebar-row) - var(--size-control)) / 2) 0;
	}
	.name::selection {
		background: var(--secondary-container);
		color: var(--on-secondary-container);
	}
	.lead {
		color: var(--muted);
	}
	.row.indent {
		padding-left: 32px;
	}
	.row.more {
		color: var(--accent);
		font-weight: 500;
	}
	.lead {
		width: 24px;
		height: 24px;
		flex-shrink: 0;
		display: grid;
		place-items: center;
		color: var(--muted);
	}
	.label small {
		display: block;
		font-size: var(--text-subheadline);
		color: var(--warn);
	}
	.row.card:has(small) {
		height: auto;
		padding-block: var(--space-6);
	}
	.label {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.count {
		color: var(--muted);
		font-size: var(--text-callout);
		font-weight: 400;
	}
	.state {
		display: grid;
	}
	.arriving {
		color: var(--accent);
	}
	.pinned {
		padding: 8px;
		display: flex;
		flex-direction: column;
		gap: 4px;
		border-top: 1px solid var(--line);
	}

	.work {
		padding: var(--space-4) var(--space-12) var(--space-12);
		display: flex;
		flex-direction: column;
		gap: var(--space-6);
		color: var(--muted);
		font-size: var(--text-subheadline);
	}
	.back {
		text-align: left;
		border-radius: var(--radius-10);
	}
	.back:hover {
		background: var(--surface);
		color: var(--fg);
	}
	.back .label {
		gap: var(--space-8);
		align-items: center;
	}
	.back .name {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.work .label {
		display: flex;
		justify-content: space-between;
	}
	.work i {
		font-style: normal;
		color: var(--faint);
		font-variant-numeric: tabular-nums;
	}
	.progress {
		height: var(--space-2);
	}

	/* The rail: the same rows, labels hidden, so nothing moves between the two. */
	.rail {
		width: 56px;
	}
	.rail .label,
	.rail .count,
	.rail .shown {
		display: none;
	}
	.rail .row {
		width: 40px;
	}
</style>
