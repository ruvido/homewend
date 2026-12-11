<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- I3b: the photos a reset clock dated wrong, found by the day their camera
     says, ticked, and given the day they were taken. Nothing is written
     here: the dates go with the copy, in a .xmp beside each photo. -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { importThumbUrl, type ImportFile, type Redate } from '#lib/api.js';
	import { text } from '#lib/strings.js';
	import { takenAt, takenDay, takenTime } from '#lib/format.js';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import SecondaryButton from '#lib/components/SecondaryButton.svelte';

	let {
		files,
		redates,
		onuse,
		onback
	}: {
		files: ImportFile[];
		redates: Redate[];
		/** The picked photos were taken at when, a clock written as UTC. */
		onuse: (names: string[], when: string) => void;
		onback: () => void;
	} = $props();

	// The camera's clock is kept as UTC: read in UTC it is the clock itself.
	const utc = (iso: string) => new Date(iso);
	const dayKey = (f: ImportFile) => (f.taken ? f.taken.slice(0, 10) : '');

	// The days the camera says, oldest first; the files with no date last.
	const days = $derived.by(() => {
		const by = new Map<string, ImportFile[]>();
		for (const f of files) {
			const list = by.get(dayKey(f));
			if (list) list.push(f);
			else by.set(dayKey(f), [f]);
		}
		return [...by.entries()].sort(([a], [b]) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)));
	});
	// The date given to each file already, by its path.
	const given = $derived(new Map(redates.flatMap((r) => r.names.map((n) => [n, r.when] as const))));

	let picked = $state(new Set<string>());
	let opened = $state(new Set<string>());
	const flip = (set: Set<string>, keys: string[], on: boolean) => {
		const next = new Set(set);
		for (const k of keys) {
			if (on) next.add(k);
			else next.delete(k);
		}
		return next;
	};

	const chosen = $derived(files.filter((f) => picked.has(f.path)));
	const clocks = $derived(chosen.filter((f) => f.taken).map((f) => utc(f.taken!).getTime()).sort((a, b) => a - b));
	const first = $derived(clocks.length ? new Date(clocks[0]) : null);
	const last = $derived(clocks.length ? new Date(clocks[clocks.length - 1]) : null);

	// The date and time given, as the date-time field writes it: the first
	// picked photo's own until changed.
	let when = $state('');
	$effect(() => {
		// Nothing picked: the next photos picked bring their own time.
		if (chosen.length === 0) when = '';
		else if (!when && first) when = first.toISOString().slice(0, 16);
	});
	const whenDate = $derived(when ? new Date(when + ':00Z') : null);
	const goesTo = $derived(
		whenDate ? `${whenDate.getUTCFullYear()}/${String(whenDate.getUTCMonth() + 1).padStart(2, '0')}` : ''
	);

	function use() {
		if (!whenDate || chosen.length === 0) return;
		onuse(
			chosen.map((f) => f.path),
			whenDate.toISOString().replace('.000Z', 'Z')
		);
		picked = new Set();
		when = '';
	}
</script>

<div class="dates">
	<button class="back" onclick={onback}><Icon name="chevron-right" size={14} />{text.backToPlan}</button>
	<h1>{text.anyDatesWrong}</h1>
	<p class="lead">{text.anyDatesWrongLead}</p>
	<div class="split">
		<section class="days">
			{#each days as [day, list] (day)}
				{@const all = list.every((f) => picked.has(f.path))}
				{@const open = opened.has(day)}
				<div class="day" class:open>
					<input
						type="checkbox"
						checked={all}
						indeterminate={!all && list.some((f) => picked.has(f.path))}
						onchange={(e) => (picked = flip(picked, list.map((f) => f.path), e.currentTarget.checked))}
						aria-label={day ? takenDay(utc(day)) : text.noDate}
					/>
					<button class="name" onclick={() => (opened = flip(opened, [day], !open))}>
						<Icon name="chevron-right" size={16} />{day ? takenDay(utc(day)) : text.noDate}
					</button>
					<span class="count">{list.length.toLocaleString('en')}</span>
				</div>
				{#if open}
					<div class="tiles">
						{#each list as f (f.path)}
							{@const on = picked.has(f.path)}
							<button class="tile" class:on title={f.path} onclick={() => (picked = flip(picked, [f.path], !on))}>
								{#if f.video}<span class="video"><Icon name="film" size={20} /></span>{:else}<img src={importThumbUrl(f.path)} alt={f.path} loading="lazy" />{/if}
								<span class="tick"><Icon name={on ? 'check-circle' : 'circle'} size={20} /></span>
								{#if given.has(f.path)}<span class="given">{takenDay(utc(given.get(f.path)!))}</span>{/if}
							</button>
						{/each}
					</div>
				{/if}
			{/each}
		</section>
		{#if chosen.length > 0}
			<aside class="panel">
				<b class="picked">{text.photosPicked(chosen.length)}</b>
				{#if first && last}
					<span class="label">{text.cameraSays}</span>
					<span>{first.getTime() === last.getTime() ? takenAt(first) : `${takenAt(first)} – ${takenTime(last)}`}</span>
				{/if}
				<label class="label" for="when">{text.takenOn}</label>
				<input id="when" type="datetime-local" bind:value={when} />
				{#if goesTo}
					<p class="where">
						{text.goInto}
						<b>{goesTo}</b>{#if first && last && Math.round((last.getTime() - first.getTime()) / 1000) > 0}{text.keepingBetween(Math.round((last.getTime() - first.getTime()) / 1000))}{/if}.
						{text.xmpBeside(chosen[0].path.split('/').pop() ?? '')}
					</p>
				{/if}
				<div class="actions">
					<PrimaryButton disabled={!whenDate} onclick={use}>{text.useThisDate}</PrimaryButton>
					<SecondaryButton onclick={() => ((picked = new Set()), (when = ''))}>{text.cancel}</SecondaryButton>
				</div>
			</aside>
		{/if}
	</div>
</div>

<style>
	.dates {
		width: 100%;
		display: flex;
		flex-direction: column;
		gap: var(--space-16);
	}
	.back {
		display: inline-flex;
		align-items: center;
		gap: var(--space-4);
		align-self: flex-start;
		color: var(--accent);
		font-weight: var(--weight-semibold);
	}
	.back :global(svg) {
		transform: rotate(180deg);
	}
	h1 {
		font-size: var(--text-title-1);
		font-weight: var(--weight-bold);
		color: var(--fg);
	}
	.lead {
		max-width: var(--size-lead);
		color: var(--muted);
	}
	.split {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-24);
		align-items: flex-start;
	}
	.days {
		flex: 1 1 var(--size-years-panel);
		min-width: 0;
	}
	.day {
		display: flex;
		align-items: center;
		gap: var(--space-8);
		min-height: var(--size-list-line);
		border-bottom: var(--size-hairline) solid var(--line);
	}
	.day input {
		accent-color: var(--accent);
	}
	.day .name {
		flex: 1;
		display: inline-flex;
		align-items: center;
		gap: var(--space-4);
		text-align: left;
		color: var(--fg);
		font-weight: var(--weight-semibold);
	}
	.day.open .name :global(svg) {
		transform: rotate(90deg);
	}
	.count {
		color: var(--muted);
		font-variant-numeric: tabular-nums;
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(8, minmax(0, 1fr));
		gap: var(--space-8);
		padding: var(--space-8) 0;
	}
	.tile {
		position: relative;
		aspect-ratio: 1;
		border-radius: var(--radius-6);
		overflow: hidden;
		background: var(--soft);
	}
	.tile img {
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	.tile.on {
		background: var(--accent-soft);
	}
	.tile.on img {
		scale: var(--size-picked);
		border-radius: var(--radius-6);
	}
	.video {
		width: 100%;
		height: 100%;
		display: grid;
		place-items: center;
		color: var(--muted);
	}
	.tick {
		position: absolute;
		top: var(--space-8);
		left: var(--space-8);
		display: grid;
		color: var(--on-photo);
		filter: drop-shadow(0 0 var(--space-2) var(--scrim)) drop-shadow(0 var(--size-hairline) var(--space-2) var(--scrim));
	}
	.tile.on .tick {
		color: var(--accent);
		background: var(--bg);
		border-radius: var(--radius-full);
		filter: none;
	}
	.given {
		position: absolute;
		left: 0;
		right: 0;
		bottom: 0;
		padding: var(--space-2) var(--space-4);
		background: var(--scrim-photo-foot);
		color: var(--on-photo);
		font-size: var(--text-footnote);
	}
	.panel {
		flex: 0 1 var(--size-years-panel);
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
		padding: var(--space-20);
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-16);
		background: var(--surface);
		position: sticky;
		top: 0;
	}
	.picked {
		font-size: var(--text-title-2);
		color: var(--fg);
	}
	.label {
		margin-top: var(--space-8);
		font-size: var(--text-callout);
		font-weight: var(--weight-semibold);
		color: var(--muted);
	}
	.panel input {
		height: var(--size-control);
		padding: 0 var(--control-pad-x);
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-control);
		background: var(--bg);
		color: var(--fg);
	}
	.where {
		color: var(--muted);
		font-size: var(--text-callout);
		line-height: 1.5;
	}
	.where b {
		color: var(--fg);
	}
	.actions {
		display: flex;
		gap: var(--space-12);
		margin-top: var(--space-8);
	}
</style>
