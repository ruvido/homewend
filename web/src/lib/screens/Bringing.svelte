<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- A3, A4, A5: Google preparing, the parts arriving, or paused. -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { goto } from '$app/navigation';
	import { app, jobsKnown, resumeJob, shownJob, personOfAccount } from '#lib/app.svelte.js';
	import { getLatest, getTakeouts, stopJob, type GridPhoto, type Takeout } from '#lib/api.js';
	import { onMount } from 'svelte';
	import { ago, bytes, clock, day, roughly } from '#lib/format.js';
	import { arrived, busy, failure, fraction, headline, inStrip } from '#lib/job.js';
	import { mac, text } from '#lib/strings.js';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import { chooseUrl, urlOf } from '#lib/places.js';
	import SecondaryButton from '#lib/components/SecondaryButton.svelte';
	import Avatar from '#lib/components/Avatar.svelte';
	import Arrived from '#lib/components/Arrived.svelte';
	import YearsPanel from '#lib/components/YearsPanel.svelte';

	const shown = $derived(shownJob());
	// On the Mac the closed window leaves the app running: the page can close it.
	const closable = mac && !!window.shell;
	// No download to show, once that is known: the page to start one.
	$effect(() => {
		if (jobsKnown() && !shown) goto('/choose', { replaceState: true });
	});
	const job = $derived(shown?.job);
	// Where what it brought is seen: the takeout's own import (IM2), kept under Google's job.
	const seen = $derived(job?.export ? urlOf({ kind: 'import', id: job.export }) : '/library');
	const waiting = $derived(job?.stage === 'waiting');
	// Before Google has the request: signing in checked, the export asked for.
	// Which of those steps is going on: sign-in, set up, request. A takeout
	// there already is not asked for.
	const askingStep = $derived(
		({ checking: 0, 'session-ready': 1, request: 2 } as Record<string, number>)[job?.stage ?? ''] ?? -1
	);
	const asking = $derived(!!job?.running && !job.export && askingStep >= 0);
	const paused = $derived(job && !job.running && !job.finished && !job.error && job.stage);
	// Google's password page is open in the browser: closing the window is
	// not what to do now.
	const password = $derived(job?.stage === 'first-download' && job.running);
	// Google has no photos of the year asked: nothing to resume, another to choose.
	const notOffered = $derived(job?.problem === 'not-offered');
	// Nothing of the photos is coming yet.
	const starting = $derived(!!job && (!job.stage || ['checking', 'session-ready', 'counting', 'prepare'].includes(job.stage)));
	const title = $derived(
		notOffered
			? text.notOfferedTitle(job?.year ?? 0)
			: job?.error
				? text.stoppedTitle
				: job?.finished
					? text.finishedTitle
					: paused
						? text.pausedTitle
						: job?.retry
							? text.connectionTitle
							: waiting
								? text.preparingTitle(job?.year ?? 0)
								: job?.stage === 'request'
									? text.askingTitle(job.year ?? 0)
									: password
										? text.passwordTitle
										: starting
											? text.gettingReadyTitle
											: text.bringingTitle
	);
	const lead = $derived(
		job?.error
			? inStrip(job) || notOffered
				? ''
				: failure(job)
			: job?.finished
				? text.finishedLead
				: paused
					? text.pausedLead
					: password
						? text.passwordLead
						: waiting
							? text.preparingLead
							: job?.stage === 'request'
								? text.askingLead
								: job?.stage === 'prepare'
									? text.prepareLead
									: starting
										? ''
										: text.bringingLead
	);
	// What is going on, above the title, where neither the title nor the steps say it.
	const label = $derived(
		!job || asking || password || job.finished || (job.error && !notOffered) || (paused && !job.of) || job.retry ? '' : headline(job)
	);
	const email = $derived(app.overview?.accounts.find((a) => a.id === shown?.account)?.email ?? '');

	// The takeout as Google lists it: when it was asked, until when it is kept.
	// Asked once for each takeout, answered or not: the job changes every
	// second, and the list is a page of Google's.
	let takeout = $state<Takeout | null>(null);
	let askedFor = '';
	$effect(() => {
		const id = job?.export;
		const account = shown?.account;
		if (!id || !account || askedFor === `${account} ${id}`) return;
		askedFor = `${account} ${id}`;
		getTakeouts(account).then(
			(l) => (takeout = l.find((t) => id.startsWith(t.id)) ?? null),
			() => {}
		);
	});

	// The photos that arrived last, refreshed while they arrive.
	let latest = $state<GridPhoto[]>([]);
	onMount(() => {
		const load = () => getLatest().then((l) => (latest = l), () => {});
		load();
		const t = setInterval(load, 5000);
		return () => clearInterval(t);
	});

	// How long the step going on has lasted, from when the engine began it: a
	// number that moves says the wait is alive, and reopening the window does
	// not start it again.
	let tick = $state(Date.now());
	// A step not begun yet is counted from when the window opened.
	const opened = Date.now();
	const stageSince = $derived(job?.stageSince ? new Date(job.stageSince).getTime() : opened);
	onMount(() => {
		const t = setInterval(() => (tick = Date.now()), 1000);
		return () => clearInterval(t);
	});
	let now = $state(Date.now());
	onMount(() => {
		const t = setInterval(() => (now = Date.now()), 30000);
		return () => clearInterval(t);
	});
	const elapsed = $derived(text.elapsed(Math.max(0, Math.floor((tick - stageSince) / 1000))));
	// While Google prepares it, the wait is counted from when Google got the
	// request, as its own list says; until that is read, from when this began.
	const waited = $derived(
		text.elapsed(Math.max(0, Math.floor((tick - (takeout ? new Date(takeout.Created).getTime() : stageSince)) / 1000)))
	);
	const sameDay = (d: Date) => new Date(now).toDateString() === d.toDateString();

	const left = $derived(
		shown && app.left[shown.account] ? text.aboutTime(roughly(app.left[shown.account])) : ''
	);
</script>

<div class="page">
	{#if !shown || !job}
		<!-- Known within a second: a download, or the page to start one. -->
	{:else}
		<div class="left">
			{#if label}
				<span class="pill" class:warn={notOffered} class:live={job.running}
					>{#if busy(job) || (waiting && job.running)}<span class="spin"><Icon name="arrow-repeat" size={14} /></span>{:else}<i></i>{/if}{label}{busy(job) ? ` · ${elapsed}` : ''}</span
				>
			{/if}
			<h1>{title}</h1>
			{#if lead}<p class="lead">{lead}</p>{/if}
			{#if email}<span class="who"><Avatar account={{ id: shown.account, name: email, email, shown: true }} index={personOfAccount(shown.account)} />{email}</span>{/if}
			{#if notOffered && job.offered?.length}
				<div class="chips">
					{#each [...job.offered].sort((a, b) => b - a) as y (y)}
						<button class="chip" onclick={() => goto(chooseUrl(shown.account, y))}>{y}</button>
					{/each}
				</div>
			{/if}
			{#if asking}
				<ol class="steps">
					{#each text.askingSteps as st, i (i)}
						<li class:now={i === askingStep} class:done={i < askingStep}>
							{#if i < askingStep}<Icon name="check-circle" size={20} />{:else if i === askingStep}<span class="spin"><Icon name="arrow-repeat" size={20} /></span>{:else}<Icon name="circle" size={20} />{/if}
							{i < askingStep ? st.done : st.now}
							{#if i === askingStep}<time>{elapsed}</time>{/if}
						</li>
					{/each}
				</ol>
			{:else if waiting}
				<div class="numbers">
					{#if takeout}
						{@const asked = new Date(takeout.Created)}
						<div><b>{waited}</b><span>{sameDay(asked) ? text.waitingAskedAt(clock(asked)) : text.waitingAskedOn(day(asked))}</span></div>
					{/if}
					{#if job.lastLooked}
						<div><b>{ago(new Date(job.lastLooked), new Date(now))}</b><span>{text.lastLooked}</span></div>
					{/if}
					<div><b>{text.sevenDays}</b><span>{text.keepsOnceReady}</span></div>
				</div>
			{:else if job.total > 0}
				<div class="progress"><b style:width="{fraction(job) * 100}%"></b></div>
				<div class="numbers">
					<div><b>{text.gbOf(bytes(job.done), bytes(job.total))}</b><span>{text.downloaded}</span></div>
					<div><b>{(app.overview?.total ?? 0).toLocaleString('en')}</b><span>{text.inFolder(app.overview?.total ?? 0)}</span></div>
					{#if left && !paused}<div><b>{left}</b><span>{text.leftAtSpeed}</span></div>{/if}
					{#if paused && takeout?.Expires}<div><b>{day(new Date(takeout.Expires))}</b><span>{text.keepsUntil}</span></div>{/if}
				</div>
			{/if}
			<div class="actions">
				{#if job.running}
					<SecondaryButton onclick={() => stopJob(shown.account)}>{text.pause}</SecondaryButton>
				{:else if notOffered}
					<PrimaryButton onclick={() => goto(chooseUrl(shown.account, 0))}>{text.chooseAnother}</PrimaryButton>
				{:else if job.finished}
					<PrimaryButton onclick={() => ((app.stripClosed = 'finished'), goto('/library'))}>{text.seeLibraryNow}</PrimaryButton>
				{:else}
					<PrimaryButton onclick={() => resumeJob(shown.account, job)}>{text.resume}</PrimaryButton>
				{/if}
			</div>
			{#if !waiting && latest.length > 0 && arrived(job)}
				<Arrived label={paused ? text.lastArrived : text.justArrived} photos={latest} to={seen} />
			{/if}
		</div>
		{#if waiting || asking}
			<section class="card">
				<h2>{text.canClose}</h2>
				<p>{text.canCloseDesc}</p>
				{#if closable}
					<div class="close"><SecondaryButton onclick={() => window.shell?.closeWindow()}><Icon name="x-lg" size={16} />{text.closeWindow}</SecondaryButton></div>
					<p class="quit"><Icon name="arrow-counterclockwise" size={16} />{text.quitStops}</p>
				{/if}
				<p>{text.stepsNext}</p>
				<ol>
					{#if asking}<li class="now"><span class="spin"><Icon name="arrow-repeat" size={16} /></span>{text.stepAsks}</li>{/if}
					<li class:now={waiting}>{#if waiting}<span class="spin"><Icon name="arrow-repeat" size={16} /></span>{:else}<Icon name="hourglass-split" size={16} />{/if}{text.stepPrepares}</li>
					<li><Icon name="folder" size={16} />{text.stepDownloads}</li>
					<li><Icon name="check-circle" size={16} />{text.stepLands}</li>
					<li><Icon name="check-circle" size={16} />{text.stepNotify}</li>
				</ol>
				{#if waiting}<a class="link" href="https://takeout.google.com/manage" target="_blank" rel="noreferrer">{text.seeOnTakeout}<Icon name="arrow-right" size={14} /></a>{/if}
			</section>
		{/if}
		{#if !waiting && !asking && (job.years.length > 0 || job.unassigned > 0)}
			<YearsPanel title={text.byYear} legend={text.byYearLegend}>
				{#each job.years as y (y.year)}
					{@const done = y.of > 0 && y.arrived >= y.of}
					<!-- Photos land when their part is whole: until then a takeout of
					     this year alone moves with the bytes, any year by its spinner. -->
					{@const share = job.year && String(job.year) === y.year ? Math.max(fraction(job), y.of ? y.arrived / y.of : 0) : y.of ? y.arrived / y.of : 0}
					<div class="year">
						<span class="folder"><Icon name="folder" size={18} /></span>
						<span class="name">{y.year || text.noDate}</span>
						<span class="count" class:done>{y.arrived.toLocaleString('en')} / {y.of.toLocaleString('en')}</span>
						{#if !done && job.running}<span class="spin turning"><Icon name="arrow-repeat" size={16} /></span>{/if}
						<span class="state">
							{#if done}<Icon name="check-circle" size={18} />{:else}<span class="progress"><b style:width="{share * 100}%"></b></span>{/if}
						</span>
					</div>
				{/each}
				{#if job.unassigned > 0}
					<div class="year sorting">
						<span class="folder"><Icon name="folder" size={18} /></span>
						<span class="name">{text.stillSorting}<small>{text.stillSortingDesc}</small></span>
						<span class="count">{job.unassigned.toLocaleString('en')}</span>
						<span class="state arriving"><Icon name="hourglass-split" size={18} /></span>
					</div>
				{/if}
			</YearsPanel>
		{/if}
	{/if}
</div>

<style>
	/* In a narrow window the card goes under the text rather than squeeze it. */
	.page {
		height: 100%;
		display: flex;
		flex-wrap: wrap;
		gap: 40px;
		padding: 64px 40px 40px;
		align-items: flex-start;
	}
	.left {
		flex: 1 1 360px;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 16px;
		align-items: flex-start;
	}
	.pill {
		height: 28px;
		padding: 0 12px;
		display: inline-flex;
		align-items: center;
		gap: 8px;
		border-radius: 999px;
		background: var(--accent-soft);
		color: var(--accent);
		font-size: var(--text-callout);
		font-weight: 600;
	}
	.pill i {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: currentColor;
	}
	/* While the engine works the dot breathes: the screen is alive. */
	.pill.live i {
		animation: pulse var(--motion-pulse) ease-in-out infinite;
	}
	@keyframes pulse {
		50% {
			opacity: 0.25;
		}
	}
	.spin {
		display: grid;
	}
	.pill.warn {
		background: var(--warn-soft);
		color: var(--warn);
	}
	h1 {
		font-size: var(--text-hero);
		font-weight: 700;
		letter-spacing: -2px;
		line-height: 1.05;
		color: var(--fg);
		white-space: pre-line;
	}
	.lead {
		font-size: var(--text-title-2);
		line-height: 1.5;
		color: var(--muted);
		max-width: 560px;
	}
	.who {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		padding: 4px 12px 4px 4px;
		border: 1px solid var(--border);
		border-radius: 999px;
		color: var(--fg);
		font-weight: 600;
	}
	.progress {
		width: 100%;
	}
	.steps {
		list-style: none;
		margin: 0;
		display: flex;
		flex-direction: column;
		gap: 14px;
		padding: 16px 0 0;
		font-size: var(--text-title-3);
		color: var(--faint);
	}
	.steps li {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.steps li.done {
		color: var(--muted);
	}
	.steps li.done :global(svg) {
		color: var(--ok);
	}
	.steps li.now {
		color: var(--fg);
		font-weight: 600;
	}
	.steps li.now :global(svg) {
		color: var(--accent);
	}
	.steps time {
		font-family: var(--font-mono);
		font-weight: normal;
		color: var(--muted);
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.chip {
		height: 32px;
		padding: 0 12px;
		border: 1px solid var(--border);
		border-radius: 8px;
		font-size: var(--text-callout);
		color: var(--text);
	}
	.chip:hover {
		border-color: var(--accent);
		color: var(--accent);
	}
	.numbers {
		display: flex;
		flex-wrap: wrap;
		gap: 16px 40px;
	}
	.numbers b {
		display: block;
		font-size: var(--text-title-1);
		font-weight: 700;
		color: var(--fg);
	}
	.numbers span {
		font-size: var(--text-callout);
		color: var(--muted);
	}
	.actions {
		display: flex;
		align-items: center;
		gap: 24px;
	}
	.link {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		color: var(--accent);
		font-weight: 600;
		text-decoration: none;
		font-size: var(--text-callout);
	}
	.card {
		width: min(var(--size-years-panel), 100%);
		flex-shrink: 0;
		display: flex;
		flex-direction: column;
		gap: 12px;
		padding: 24px;
		border: 1px solid var(--border);
		border-radius: 16px;
		background: var(--soft);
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
	.card .quit {
		display: flex;
		gap: 8px;
	}
	.quit :global(svg) {
		flex: none;
		margin-top: 2px;
		color: var(--ok);
	}
	.card ol {
		list-style: none;
		padding: 0;
		margin: 0;
		display: flex;
		flex-direction: column;
		gap: 10px;
	}
	.card li {
		display: flex;
		align-items: center;
		gap: 10px;
		color: var(--muted);
		font-size: var(--text-body);
	}
	.card li.now {
		color: var(--fg);
		font-weight: 600;
	}
	.card li.now :global(svg) {
		color: var(--accent);
	}
	.sorting .name {
		display: flex;
		flex-direction: column;
	}
	.sorting small {
		font-size: var(--text-callout);
		color: var(--faint);
		font-weight: 400;
	}
	/* Above the panel's green: still arriving. */
	.year .state.arriving,
	.year .turning {
		color: var(--accent);
	}
	.year .progress {
		width: 40px;
		height: var(--space-4);
	}
</style>
