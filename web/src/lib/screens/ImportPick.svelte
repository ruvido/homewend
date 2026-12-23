<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- I5, I5b, I5c: the photos inside a group that stays out, a project most
     often, picked one by one. The likely photos first; the rest, by kind,
     when asked. An Aperture library: the previews that are the only copy of
     a photo, then its originals. Each with its size. A folder with photos of
     no camera's date: those, then the others, each with its day. -->
<script lang="ts">
	import Pill from '#lib/components/Pill.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { untrack } from 'svelte';
	import { importThumbUrl, type ImportFile, type ImportGroup } from '#lib/api.js';
	import { text } from '#lib/strings.js';
	import { takenSpan } from '#lib/format.js';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';

	let {
		group,
		files,
		onpick,
		onback
	}: {
		group: ImportGroup;
		files: ImportFile[];
		onpick: (paths: string[]) => void;
		onback: () => void;
	} = $props();

	const mine = $derived(files.filter((f) => f.group === group.folder));
	// Picked from what comes in now; changed here only.
	let picked = $state(untrack(() => new Set(mine.filter((f) => f.in).map((f) => f.path))));
	// An Aperture library with previews standing for originals not found.
	const matched = $derived(!!group.only_here);
	// One with photos of no camera's date: those first, each with the date it takes.
	const undated = $derived(!!group.dating && !matched && group.kind !== 'project');
	// Their sections are two of a kind: each is picked whole, none is hidden.
	const halves = $derived(matched || undated);
	// A project opens on its likely photos; a group with no camera's dates
	// has none such, and opens on all of it.
	let all = $state(untrack(() => group.kind !== 'project'));
	// A camera's date and a real size: a photo. No date but a real size:
	// maybe one. A few hundred pixels: an icon or a logo.
	const kinds = $derived(
		undated
			? [
					{ name: text.pickUndated, files: mine.filter((f) => f.undated) },
					{ name: text.pickDated, files: mine.filter((f) => !f.undated) }
				]
			: matched
			? [
					{ name: text.pickOnly, files: mine.filter((f) => f.only) },
					{ name: text.pickOriginals, files: mine.filter((f) => !f.only) }
				]
			: [
					{ name: text.pickPhotos, files: mine.filter((f) => (f.taken || f.video) && !f.small) },
					{ name: text.pickMaybe, files: mine.filter((f) => !f.taken && !f.video && !f.small) },
					{ name: text.pickIcons, files: mine.filter((f) => f.small) }
				]
	);
	const shown = $derived(all ? kinds.filter((k) => k.files.length > 0) : kinds.slice(0, 1));
	// Thousands of tiles at once hold the window for seconds: a screenful
	// and more first, the rest as the scroll nears the end.
	const step = 400;
	let limit = $state(step);
	const total = $derived(shown.reduce((n, k) => n + k.files.length, 0));
	const before = $derived(shown.map((_, i) => shown.slice(0, i).reduce((n, k) => n + k.files.length, 0)));
	function nearEnd(node: Element) {
		// Watched in the page that scrolls, a screen ahead of its end.
		let root = node.parentElement;
		while (root && !/auto|scroll/.test(getComputedStyle(root).overflowY)) root = root.parentElement;
		const seen = new IntersectionObserver((e) => e[0].isIntersecting && (limit += step), { root, rootMargin: '0px 0px 100% 0px' });
		seen.observe(node);
		return () => seen.disconnect();
	}
	function flip(path: string) {
		const next = new Set(picked);
		if (!next.delete(path)) next.add(path);
		picked = next;
	}
	// A section all picked is cleared; else all of it picked.
	function flipAll(list: ImportFile[], on: boolean) {
		const next = new Set(picked);
		for (const f of list) {
			if (on) next.add(f.path);
			else next.delete(f.path);
		}
		picked = next;
	}
</script>

<div class="pick">
	<button class="back" onclick={onback}><Icon name="chevron-right" size={14} />{text.backToPlan}</button>
	<Pill tone="accent">{group.folder}</Pill>
	<h1>{halves ? text.whichPhotos : text.whichAreYours}</h1>
	{#if !halves}<p class="lead">{text.pickLead(group.folder, group.kind)}</p>{/if}
	{#each shown as k, i (k.name)}
		{@const every = k.files.length > 0 && k.files.every((f) => picked.has(f.path))}
		<section>
			<header>
				<h2>{k.name}</h2>
				<span
					>{k.files.length.toLocaleString('en')}{#if halves}{' · '}<button class="link" onclick={() => flipAll(k.files, !every)}>{every ? text.pickNoneOf : text.pickAll}</button>{/if}</span
				>
			</header>
			{#if k.files.length === 0}
				<p class="none">{text.pickNone}</p>
			{/if}
			<div class="tiles" class:icons={k.name === text.pickIcons}>
				{#each k.files.slice(0, Math.max(0, limit - before[i])) as f (f.path)}
					{@const on = picked.has(f.path)}
					<button class="cell" title={f.path} onclick={() => flip(f.path)}>
						<span class="tile" class:on>
							{#if f.video}<span class="video"><Icon name="film" size={20} /></span>{:else}<img src={importThumbUrl(f.path)} alt={f.path} loading="lazy" />{/if}
							<span class="tick"><Icon name={on ? 'check-circle' : 'circle'} size={20} /></span>
						</span>
						{#if undated && f.taken}<small>{takenSpan(new Date(f.taken), new Date(f.taken))}</small>{:else if f.width && f.height}<small>{text.pixels(f.width, f.height)}</small>{/if}
					</button>
				{/each}
			</div>
		</section>
	{/each}
	<!-- Watched anew at each step: still in view after one, it brings the next. -->
	{#if limit < total}{#key limit}<div class="more" {@attach nearEnd}></div>{/key}{/if}
	{#if !halves}<button class="link" onclick={() => (all = !all)}>{all ? text.pickOnlyPhotos : text.pickShowAll(mine.length)}</button>{/if}
	<div class="bar">
		<span><b>{text.nPicked(picked.size)}</b> {text.ofImagesIn(mine.length, group.folder)}</span>
		<PrimaryButton onclick={() => onpick([...picked])}>{text.bringInThese(picked.size)}</PrimaryButton>
	</div>
</div>

<style>
	.pick {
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
	/* Each section's heading stays at the top while its photos scroll. */
	section header {
		position: sticky;
		top: calc(-1 * var(--page-top));
		z-index: 1;
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		padding: var(--space-8) 0;
		border-bottom: var(--size-hairline) solid var(--line);
		background: var(--bg);
	}
	h2 {
		font-size: var(--text-title-3);
		font-weight: var(--weight-semibold);
		color: var(--fg);
	}
	section header span,
	.none {
		color: var(--muted);
		font-variant-numeric: tabular-nums;
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(8, minmax(0, 1fr));
		gap: var(--space-8);
		padding: var(--space-8) 0;
	}
	.tiles.icons {
		grid-template-columns: repeat(12, minmax(0, 1fr));
	}
	.cell {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		text-align: left;
	}
	.cell small {
		font-size: var(--text-callout);
		color: var(--muted);
		font-variant-numeric: tabular-nums;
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
	.icons .tile img {
		object-fit: contain;
		padding: var(--space-8);
	}
	.video {
		width: 100%;
		height: 100%;
		display: grid;
		place-items: center;
		color: var(--muted);
	}
	/* Picked as in the library (K1): the photo shrinks in an accent frame,
	   its circle filled. */
	.tick {
		position: absolute;
		top: var(--space-8);
		left: var(--space-8);
		display: grid;
		color: var(--on-photo);
		filter: drop-shadow(0 0 var(--space-2) var(--scrim)) drop-shadow(0 var(--size-hairline) var(--space-2) var(--scrim));
	}
	.tile.on {
		background: var(--accent-soft);
	}
	.tile.on img {
		scale: var(--size-picked);
		border-radius: var(--radius-6);
	}
	.tile.on .tick {
		color: var(--accent);
		background: var(--bg);
		border-radius: var(--radius-full);
		filter: none;
	}
	.link {
		align-self: flex-start;
		color: var(--accent);
		font-weight: var(--weight-semibold);
	}
	/* At the window's foot whatever the scroll: past the page's padding,
	   which would leave photos showing under it, and its ground and line
	   drawn out to the page's sides, which clip them. */
	.bar {
		position: sticky;
		bottom: calc(-1 * var(--page-foot));
		z-index: 1;
		margin-bottom: calc(-1 * var(--page-foot));
		padding: var(--space-16) 0;
		box-shadow:
			0 0 0 100vmax var(--bg),
			0 calc(-1 * var(--size-hairline)) 0 100vmax var(--line);
		clip-path: inset(calc(-1 * var(--size-hairline)) -100vmax 0);
		display: flex;
		align-items: center;
		gap: var(--space-16);
		background: var(--bg);
		color: var(--muted);
	}
	.bar span {
		flex: 1;
	}
	.bar b {
		color: var(--fg);
		font-weight: var(--weight-semibold);
	}
	.more {
		height: var(--size-hairline);
	}
</style>
