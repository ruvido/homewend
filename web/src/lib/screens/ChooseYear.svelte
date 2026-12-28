<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- A2c, A2d: the years the account has on Google, how many photos each; one to bring home. -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { app, sidebarOf, startFailure, startJob } from '#lib/app.svelte.js';
	import { getLibrary, getTakeouts, type Takeout } from '#lib/api.js';
	import { Years } from '#lib/years.svelte.js';
	import { chooseUrl } from '#lib/places.js';
	import { radios } from '#lib/radios.js';
	import { day } from '#lib/format.js';
	import { text } from '#lib/strings.js';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import Foot from '#lib/components/Foot.svelte';
	import StepPage from '#lib/components/StepPage.svelte';

	// The account the address names; one that is gone, the first.
	const accounts = $derived(app.overview ? sidebarOf(app.overview).accounts : []);
	const account = $derived.by(() => {
		const a = page.url.searchParams.get('account') ?? '';
		return accounts.some((x) => x.id === a) ? a : (accounts[0]?.id ?? '');
	});
	const email = $derived(app.overview?.accounts.find((a) => a.id === account)?.email ?? '');
	const years = new Years(() => account);
	// The year the address names keeps its row, whatever Google has of it.
	const named = Number(page.url.searchParams.get('year')) || 0;
	let year = $state(named);
	let failed = $state('');

	// Until the count is in, every year from this one back, to choose from at
	// once: a count takes minutes. A year Google has nothing from is said so,
	// here once counted, else when the download asks for it.
	const thisYear = new Date().getFullYear();
	const every = Array.from({ length: thisYear - 1990 + 1 }, (_, n) => thisYear - n);
	// Rows shown before the count stay where they are when it comes, the
	// empty years with their 0: nothing moves under the pointer.
	let uncounted = $state(false);
	$effect(() => {
		if (years.counts?.counting && !years.counted) uncounted = true;
	});
	const list = $derived.by(() => {
		// Nothing for the instant before the engine says whether it has a count.
		if (!years.counts) return [];
		const counted = years.counted;
		const known = new Map((counted ?? []).map((c) => [c.year, c]));
		const more = !counted || uncounted ? every : named ? [named] : [];
		return [...new Set([...known.keys(), ...more])].sort((a, b) => b - a).map((y) => known.get(y) ?? { year: y, items: counted ? 0 : -1, videos: 0 });
	});
	const empty = $derived(!!year && !!years.counted && !years.counted.some((c) => c.year === year));
	const running = $derived(app.jobs[account]?.running ?? false);
	const hint = $derived.by(() => {
		if (failed) return failed;
		if (running) return text.alreadyBringing;
		if (empty) return text.notOfferedTitle(year);
		const items = year ? years.itemsOf(year) : undefined;
		return items === undefined ? text.notifyWhenReady : `${text.itemsCount(items)}. ${text.notifyWhenReady}`;
	});

	// The years already asked of Google, each as its last takeout stands: so
	// that one is not asked twice without knowing it.
	type Asked = { state: keyof typeof text.askedYear; day: string };
	let takeouts = $state<Takeout[]>([]);
	$effect(() => {
		const a = account;
		takeouts = [];
		if (a) getTakeouts(a).then((l) => a === account && (takeouts = l), () => {});
	});
	const asked = $derived.by(() => {
		const by = new Map<number, Asked>();
		// Newest first, as Google lists them: the first of a year is its last.
		for (const t of takeouts) {
			if (!t.known || !t.year || by.has(t.year)) continue;
			const l = t.local;
			const state =
				l && l.of > 0 && l.parts >= l.of
					? 'downloaded'
					: t.status === 'preparing'
						? 'preparing'
						: t.status === 'expired'
							? 'expired'
							: l && l.parts > 0
								? 'partly'
								: 'ready';
			const d = new Date(t.Created);
			by.set(t.year, { state, day: day(d) });
		}
		return by;
	});

	// The year picked is in view, the one an address named included.
	function reveal(node: HTMLElement, on: boolean) {
		if (on) node.scrollIntoView({ block: 'nearest' });
		return { update: (now: boolean) => now && node.scrollIntoView({ block: 'nearest' }) };
	}

	async function start() {
		failed = '';
		if (!year) return;
		const { dir } = await getLibrary();
		if (!dir) return (failed = text.libraryFirst);
		try {
			await startJob({ account, year });
			goto('/bringing');
		} catch (e) {
			failed = startFailure(e);
		}
	}
</script>

<StepPage title={text.whichYear} lead={email ? text.whichYearLead(email) : ''}>
	<div class="list">
		<header><span>{text.yearsHead}</span><span>{years.counted ? text.yearsLegend : years.finding ? text.countingPhotos : ''}</span></header>
		<div class="rows" role="radiogroup" aria-label={text.whichYear} {@attach radios(() => (running ? goto('/bringing') : !empty && start()))}>
			{#each list as y (y.year)}
				<button role="radio" tabindex={y.year === (year || list[0]?.year) ? 0 : -1} aria-checked={year === y.year} class:on={year === y.year} onclick={() => (year = y.year)} use:reveal={year === y.year}>
					<span class="radio"></span>
					<span class="folder"><Icon name="folder-fill" size={18} /></span>
					<span class="name">{y.year}</span>
					{#if asked.get(y.year)}
						{@const a = asked.get(y.year)!}
						<span class="asked {a.state}">
							{#if a.state === 'downloaded'}<Icon name="check-circle" size={12} />{:else if a.state === 'expired'}<Icon name="calendar-x" size={12} />{:else if a.state === 'preparing'}<Icon name="hourglass-split" size={12} />{:else}<Icon name="cloud-arrow-down" size={12} />{/if}
							{text.askedYear[a.state]} · {text.askedOn(a.day)}
						</span>
					{/if}
					<span class="videos">{y.videos > 0 ? text.videosCount(y.videos) : ''}</span>
					<span class="count">{y.items >= 0 ? y.items.toLocaleString('en') : ''}</span>
				</button>
			{/each}
		</div>
	</div>
	<!-- An old count stays offered when counting again fails: said so, with its day. -->
	{#if years.counts?.error && years.counted && years.counts.counted}<p class="note">{text.recountFailed(day(new Date(years.counts.counted)))}</p>{/if}

	{#snippet foot()}
		<Foot onback={() => goto(chooseUrl(account))} {hint} err={!!failed}>
			{#if running}
				<PrimaryButton onclick={() => goto('/bringing')}>{text.seeDownload}</PrimaryButton>
			{:else}
				<PrimaryButton disabled={!year || empty} onclick={start}>{year && !empty ? text.startYear(year) : text.download}</PrimaryButton>
			{/if}
		</Foot>
	{/snippet}
</StepPage>

<style>
	.list {
		width: 100%;
		flex: 1;
		min-height: 240px;
		display: flex;
		flex-direction: column;
		padding: var(--space-16) 0 0;
		border: 1px solid var(--border);
		border-radius: 16px;
		background: var(--surface);
		text-align: left;
		overflow: hidden;
	}
	header {
		display: flex;
		justify-content: space-between;
		margin: 0 var(--space-24);
		padding: 0 12px 10px;
		border-bottom: 1px solid var(--line);
		font-size: var(--text-callout);
		color: var(--muted);
	}
	/* Its bar at the card's edge, thin as a panel's. */
	.rows {
		padding: 0 var(--space-24);
		scrollbar-width: thin;
		scrollbar-color: var(--field) transparent;
		flex: 1;
		overflow-y: auto;
	}
	.rows button {
		width: 100%;
		height: 44px;
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 0 12px;
		border-bottom: 1px solid var(--line);
		text-align: left;
		/* Inside: the list clips what is out of a row. */
		outline-offset: calc(-1 * var(--size-focus));
	}
	.rows button.on {
		border-radius: 10px;
		border-bottom-color: transparent;
		background: var(--accent-soft);
	}
	.radio {
		flex: none;
		width: 16px;
		height: 16px;
		border-radius: 50%;
		border: 1.5px solid var(--faint);
	}
	.on .radio {
		border: 5px solid var(--accent);
	}
	.folder {
		display: grid;
		color: var(--folder);
	}
	.name {
		flex: 1;
		font-weight: 500;
		color: var(--fg);
	}
	.on .name,
	.on .count {
		font-weight: 700;
		color: var(--accent);
	}
	.asked {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		padding: 3px 8px;
		border-radius: 999px;
		font-size: var(--text-callout);
		font-weight: 600;
		white-space: nowrap;
		color: var(--accent);
		background: var(--accent-soft);
	}
	.asked.downloaded {
		color: var(--ok);
		background: var(--ok-soft);
	}
	.asked.expired {
		color: var(--muted);
		background: var(--soft);
	}
	.videos {
		width: 100px;
		text-align: right;
		font-size: var(--text-callout);
		color: var(--muted);
	}
	.count {
		width: 64px;
		text-align: right;
		color: var(--text);
		font-variant-numeric: tabular-nums;
	}
	.note {
		color: var(--muted);
		font-size: var(--text-callout);
	}
</style>
