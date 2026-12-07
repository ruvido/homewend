<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import Avatar from './Avatar.svelte';
	import Menu, { folderItems, type MenuItem } from './Menu.svelte';
	import RenamePerson from './RenamePerson.svelte';
	import { ejectCard, folderOf, type Card } from '#lib/api.js';
	import { app, cards as cardList, lookCards, say, watchCards } from '#lib/app.svelte.js';
	import { Opener } from '#lib/menu.svelte.js';
	import { reveal } from '#lib/motion.js';
	import { text } from '#lib/strings.js';
	import { FOLD, samePlace, type Account, type Place, type Sidebar } from '#lib/library.js';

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
	function context(e: MouseEvent, key: string, where: { profile?: string; account?: string; year?: string; album?: string; noDate?: boolean }) {
		if (rail) return;
		opener.open(e, async () => ({ path: (await folderOf(where)).path, key }));
	}
	let renaming = $state<string | null>(null);
	function items(key: string, path: string): MenuItem[] {
		const profile = key.startsWith('p:') ? key.slice(2) : null;
		const rename: MenuItem[] = profile ? [{ icon: 'pencil', label: text.renameMenu, run: () => { renaming = profile; } }] : [];
		return [...rename, ...folderItems(path)];
	}
	const years = $derived(allYears ? data.years : data.years.slice(0, FOLD.years));
	let folded = $state<Record<string, boolean>>({});
	let allAlbums = $state<Record<string, boolean>>({});

	const many = $derived(data.people.length > 1);
	const people = $derived(allPeople ? data.people : data.people.slice(0, FOLD.people));
	// Albums by account, in the accounts' order; those of the people hidden
	// are not counted. Albums the library does not tie to an account, a
	// phone's among them, form one group, after the accounts'.
	const loose = $derived(data.albums.filter((al) => !al.account));
	const groups = $derived([
		...(data.albums.some((al) => al.account)
			? data.accounts
					.map((a) => ({ account: a as Account | null, albums: data.albums.filter((al) => al.account === a.id) }))
					.filter((g) => g.albums.length > 0)
			: []),
		...(loose.length > 0 ? [{ account: null, albums: loose }] : [])
	]);
	const is = (p: Place) => samePlace(p, place);
	// On the rail a row opens the sidebar and its page; a person only opens
	// the sidebar, where their checkbox is.
	const go = (p: Place) => {
		if (rail) onexpand?.();
		onplace?.(p);
	};
	const toggle = (id: string) => (rail ? onexpand?.() : many && ontoggle?.(id));
</script>

<nav class:rail>
	<div class="scroll">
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
						<span class="check" class:on={person.shown}>
							{#if person.shown}<Icon name="check-lg" size={12} />{/if}
						</span>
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

		{#if cards.length > 0 && !rail}
			<hr />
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
		{/if}

		<hr />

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

			{#if groups.length > 0}
				<hr />
				<div class="group">
					<h2>{text.albums}</h2>
					{#each groups as g (g.account?.id ?? '')}
						{@const key = g.account?.id ?? ''}
						{@const open = !folded[key]}
						{@const list = allAlbums[key] ? g.albums : g.albums.slice(0, FOLD.albums)}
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
								<button
									class="row"
									class:indent={!!g.account}
									class:selected={is({ kind: 'album', id: album.id, name: album.name })}
									class:target={opener.menu?.key === 'al:' + album.id}
									title={album.name}
									onclick={() => go({ kind: 'album', id: album.id, name: album.name })}
									oncontextmenu={(e) => album.folder && context(e, 'al:' + album.id, { account: album.account, album: album.folder })}
								>
									<span class="label">{album.name}</span>
									<span class="count">{album.count.toLocaleString('en')}</span>
								</button>
							{/each}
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
				</div>
			{/if}
		{/if}
	</div>

	<div class="pinned">
		<!-- U2: a phone backing up, the same line, its name and its count. -->
		{#each app.backups.filter((b) => !b.state) as b (b.id)}
			<div class="work" in:reveal out:reveal={{ leaving: true }} role="progressbar" aria-label={b.name} aria-valuemin={0} aria-valuenow={b.done} aria-valuemax={b.of} title={rail ? b.name : undefined}>
				<span class="label">{b.name}<i>{text.ofTotal(b.done, b.of)}</i></span>
				<div class="track"><b style:width="{(b.done / b.of) * 100}%"></b></div>
			</div>
		{/each}
		{#if app.thumbs}
			<!-- U1: work in the background, quiet, on every page. -->
			<div class="work" in:reveal out:reveal={{ leaving: true }} role="progressbar" aria-label={text.thumbnails} aria-valuemin={0} aria-valuenow={app.thumbs.done} aria-valuemax={app.thumbs.of} title={rail ? text.thumbnails : undefined}>
				<span class="label">{text.thumbnails}<i>{text.ofTotal(app.thumbs.done, app.thumbs.of)}</i></span>
				<div class="track"><b style:width="{(app.thumbs.done / app.thumbs.of) * 100}%"></b></div>
			</div>
		{/if}
		{#if app.developingLine}
			<div class="work" in:reveal out:reveal={{ leaving: true }} role="progressbar" aria-label={text.developing} aria-valuemin={0} aria-valuenow={app.developingLine.done} aria-valuemax={app.developingLine.of} title={rail ? text.developing : undefined}>
				<span class="label">{text.developing}<i>{text.ofTotal(app.developingLine.done, app.developingLine.of)}</i></span>
				<div class="track"><b style:width="{(app.developingLine.done / app.developingLine.of) * 100}%"></b></div>
			</div>
		{/if}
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
			class:selected={is({ kind: 'takeouts' })}
			title={rail ? text.takeouts : undefined}
			onclick={() => go({ kind: 'takeouts' })}
		>
			<span class="lead"><Icon name="cloud-arrow-down" size={20} /></span>
			<span class="label">{text.takeouts}</span>
			{#if data.takeouts > 0}<span class="count">{data.takeouts}</span>{/if}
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

{#if opener.menu}<Menu items={items(opener.menu.key, opener.menu.path)} anchor={opener.menu.anchor} onclose={opener.close} />{/if}
{#if renaming}<RenamePerson profile={renaming} onclose={() => (renaming = null)} />{/if}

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
	.row.target {
		background: var(--accent-soft);
	}
	.row.folded,
	.row.folded .count {
		color: var(--faint);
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
	.check {
		width: 16px;
		height: 16px;
		flex-shrink: 0;
		display: grid;
		place-items: center;
		border-radius: 4px;
		border: 1.5px solid var(--faint);
		color: var(--on-accent);
	}
	.check.on {
		border: 0;
		background: var(--accent);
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
	.work .label {
		display: flex;
		justify-content: space-between;
	}
	.work i {
		font-style: normal;
		color: var(--faint);
		font-variant-numeric: tabular-nums;
	}
	.track {
		height: var(--space-2);
		border-radius: var(--radius-full);
		background: var(--field);
		overflow: hidden;
	}
	.track b {
		display: block;
		height: 100%;
		border-radius: var(--radius-full);
		background: var(--accent);
		transition: width var(--motion-ambient) var(--ease-out);
	}

	/* The rail: the same rows, labels hidden, so nothing moves between the two. */
	.rail {
		width: 56px;
	}
	.rail .label,
	.rail .count,
	.rail .check {
		display: none;
	}
	.rail .row {
		width: 40px;
	}
</style>
