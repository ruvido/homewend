<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- A2: everything, one year, or a takeout already made. -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { app, startFailure, startJob, personOfAccount } from '#lib/app.svelte.js';
	import { getLibrary, putLibrary } from '#lib/api.js';
	import { Years } from '#lib/years.svelte.js';
	import { chooseUrl } from '#lib/places.js';
	import { text } from '#lib/strings.js';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import Avatar from '#lib/components/Avatar.svelte';
	import Foot from '#lib/components/Foot.svelte';
	import StepPage from '#lib/components/StepPage.svelte';
	import { bytes, shortPath } from '#lib/format.js';
	import { radios } from '#lib/radios.js';
	import { sidebarOf } from '#lib/app.svelte.js';

	type Kind = 'year' | 'everything' | 'asked';
	let kind = $state<Kind>('everything');
	let dir = $state('');
	let free = $state(0);
	let failed = $state('');
	let room = $state(0);
	let tenChars = $state(0);

	const accounts = $derived(app.overview ? sidebarOf(app.overview).accounts : []);
	let account = $state('');
	// The account the address names: one just added. Without one, or once it
	// is gone, the first.
	$effect(() => {
		const a = page.url.searchParams.get('account');
		if (a) account = a;
	});
	$effect(() => {
		if (accounts.length > 0 && !accounts.some((a) => a.id === account)) account = accounts[0].id;
	});

	const running = $derived(app.jobs[account]?.running ?? false);
	// Counted here already, while the person reads: the next page lists them.
	const years = new Years(() => account);

	onMount(async () => ({ dir, free } = await getLibrary()));

	const proceed = () => (running ? goto('/bringing') : start());

	async function change() {
		const picked = await window.shell?.chooseFolder(dir);
		if (!picked) return;
		failed = '';
		try {
			await putLibrary(picked);
			({ dir, free } = await getLibrary());
		} catch {
			failed = text.placeRefused(picked);
		}
	}

	async function start() {
		failed = '';
		// A takeout from the list needs the folder too, and the list has no
		// place to choose it.
		if (!dir) return (failed = text.libraryFirst);
		if (kind === 'asked') return goto('/imports');
		if (kind === 'year') return goto(chooseUrl(account, 0));
		try {
			await startJob({ account, year: 0 });
			goto('/bringing');
		} catch (e) {
			failed = startFailure(e);
		}
	}
</script>

<StepPage title={text.chooseTitle} lead={text.chooseLead}>
	<div class="accounts">
		<div role="radiogroup" aria-label={text.whichAccount} {@attach radios(proceed)}>
		{#each accounts as a (a.id)}
			<button role="radio" tabindex={account === a.id ? 0 : -1} aria-checked={account === a.id} class:on={account === a.id} onclick={() => (account = a.id)}>
				<Avatar account={a} index={personOfAccount(a.id)} />
				<b>{a.email}</b>
			</button>
		{/each}
		</div>
		<button class="add" onclick={() => goto('/add')}><Icon name="plus-lg" size={14} />{text.addAccount}</button>
	</div>

	<div class="cards" role="radiogroup" {@attach radios(proceed)} aria-label={text.chooseTitle}>
		<!-- svelte-ignore a11y_click_events_have_key_events -->
		<div role="radio" tabindex={kind === 'year' ? 0 : -1} aria-checked={kind === 'year'} class="card" class:on={kind === 'year'} onclick={() => (kind = 'year')}>
			<span class="title"><span class="radio"></span><h2>{text.oneYear}</h2></span>
			<p>{text.oneYearDesc}</p>
		</div>
		<!-- svelte-ignore a11y_click_events_have_key_events -->
		<div role="radio" tabindex={kind === 'everything' ? 0 : -1} aria-checked={kind === 'everything'} class="card" class:on={kind === 'everything'} onclick={() => (kind = 'everything')}>
			<span class="title"><span class="radio"></span><h2>{text.everything}</h2></span>
			<p>{text.everythingDesc}</p>
			<span class="total">{years.counted ? text.itemsCount(years.counted.reduce((n, c) => n + c.items, 0)) : ''}</span>
		</div>
		<!-- svelte-ignore a11y_click_events_have_key_events -->
		<div role="radio" tabindex={kind === 'asked' ? 0 : -1} aria-checked={kind === 'asked'} class="card" class:on={kind === 'asked'} onclick={() => (kind = 'asked')}>
			<span class="title"><span class="radio"></span><h2>{text.oneAsked}</h2></span>
			<p>{text.oneAskedDesc}</p>
		</div>
	</div>

	<div class="dest">
		<span class="folder"><Icon name="folder-fill" size={20} /></span>
		<span class="label">{text.libraryFolder}</span>
		<span class="path" title={dir} bind:clientWidth={room}>{dir ? shortPath(dir, tenChars ? Math.floor((room * 10) / tenChars) : Infinity) : text.noLibraryYet}<span class="ten" aria-hidden="true" bind:clientWidth={tenChars}>0000000000</span></span>
		{#if dir && free}<span class="free">{text.free(bytes(free))}</span>{/if}
		<button class="change" onclick={change}>{dir ? text.change : text.chooseFolder}</button>
	</div>

	{#snippet foot()}
		<Foot hint={failed || (running ? text.alreadyBringing : kind === 'everything' ? text.notifyWhenReady : '')} err={!!failed}>
			<!-- One download at a time for each account: the one running is shown
			     instead of a start the engine would refuse. -->
			<PrimaryButton onclick={proceed}>
				{running ? text.seeDownload : kind === 'year' ? text.nextChooseYear : kind === 'asked' ? text.seeTakeouts : text.startEverything}
			</PrimaryButton>
		</Foot>
	{/snippet}
</StepPage>

<style>
	.accounts,
	.accounts > div {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.accounts button {
		display: flex;
		align-items: center;
		gap: 8px;
		padding: var(--space-4) var(--space-12) var(--space-4) var(--space-4);
		border: 1px solid var(--border);
		border-radius: 999px;
		text-align: left;
	}
	.accounts button.on {
		border-color: var(--accent);
	}
	.accounts .add {
		border: 0;
		display: flex;
		align-items: center;
		gap: 6px;
		color: var(--accent);
		font-size: var(--text-callout);
		font-weight: 600;
	}
	.accounts b {
		display: block;
		font-size: var(--text-body);
		font-weight: var(--weight-semibold);
		color: var(--fg);
	}
	.cards {
		width: 100%;
		display: grid;
		grid-template-columns: repeat(3, 1fr);
		gap: 16px;
		text-align: left;
	}
	.card {
		cursor: default;
		position: relative;
		display: flex;
		flex-direction: column;
		gap: 8px;
		padding: 20px;
		border: 1px solid var(--border);
		border-radius: 16px;
		align-items: flex-start;
	}
	.card.on {
		border: 2px solid var(--accent);
		padding: 19px;
	}
	.title {
		display: flex;
		align-items: flex-start;
		gap: 12px;
	}
	.radio {
		flex: none;
		margin-top: var(--space-2);
		width: 16px;
		height: 16px;
		border-radius: 50%;
		border: 1.5px solid var(--faint);
	}
	.card.on .radio {
		border: 5px solid var(--accent);
	}
	.card h2 {
		font-size: var(--text-title-2);
		font-weight: 700;
		color: var(--fg);
	}
	.card p {
		font-size: var(--text-callout);
		line-height: 1.5;
		color: var(--muted);
	}
	/* Its line is there before the count is: the cards do not grow. */
	.total {
		min-height: 1lh;
		font-size: var(--text-callout);
		font-weight: 600;
		color: var(--fg);
	}
	.dest {
		width: 100%;
		display: flex;
		align-items: center;
		gap: 16px;
		padding: 12px 16px;
		border: 1px solid var(--border);
		border-radius: 12px;
		background: var(--soft);
		text-align: left;
	}
	.folder {
		display: grid;
		color: var(--folder);
	}
	.label {
		color: var(--muted);
		white-space: nowrap;
	}
	.free {
		color: var(--ok);
		font-size: var(--text-callout);
		white-space: nowrap;
	}
	.change {
		color: var(--accent);
		font-weight: 600;
		font-size: var(--text-callout);
		white-space: nowrap;
	}
	/* Ten characters, to measure the path's room by. */
	.ten {
		position: absolute;
		visibility: hidden;
	}
	.path {
		flex: 1;
		min-width: 0;
		font-size: var(--text-callout);
		color: var(--fg);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		user-select: text;
	}
</style>
