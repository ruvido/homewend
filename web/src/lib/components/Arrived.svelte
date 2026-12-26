<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The photos that arrived, and the way to the library (A4, J2, J3). Six
     tiles fill one by one in the order the photos came; once full, every 5–8 s
     one tile at random fades to a newer photo (the canvas note "View 4
     behaviour"). A tile shows its photo only once loaded: never a hole. -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import Viewer from '#lib/components/Viewer.svelte';
	import { goto } from '$app/navigation';
	import { onMount, untrack } from 'svelte';
	import { mark, pictureOf, turned, type GridPhoto } from '#lib/api.js';
	import { askAgain } from '#lib/retry.js';
	import { text } from '#lib/strings.js';

	// more: photos may still come. Once none will, the empty tiles go.
	// to: where they are seen, the library or their import (IM2).
	let { label, photos, more = true, to = '/library' }: { label: string; photos: GridPhoto[]; more?: boolean; to?: string } = $props();

	const TILES = 6;
	// Each tile: the photo on it, and the one it fades from.
	let tiles = $state<{ now?: GridPhoto; was?: GridPhoto }[]>(Array.from({ length: TILES }, () => ({})));
	// Photos seen, and those still to show, oldest first.
	const seen = new Set<string>();
	let waiting: GridPhoto[] = [];

	// The engine lists the newest first: what is new joins the line oldest first.
	$effect(() => {
		const fresh = photos.filter((p) => !seen.has(p.id)).reverse();
		for (const p of fresh) seen.add(p.id);
		waiting = [...waiting, ...fresh];
		// The tiles are written, not followed: only new photos run this again.
		untrack(fill);
	});
	function fill() {
		tiles = tiles.map((t) => (t.now || waiting.length === 0 ? t : { now: waiting.shift() }));
	}

	// Once full, one tile at a time takes a newer photo; none with less motion asked.
	onMount(() => {
		if (matchMedia('(prefers-reduced-motion: reduce)').matches) return;
		let timer: ReturnType<typeof setTimeout>;
		const next = () => {
			timer = setTimeout(() => {
				if (waiting.length > 0 && tiles.every((t) => t.now)) {
					const i = Math.floor(Math.random() * TILES);
					tiles[i] = { now: waiting.shift(), was: tiles[i].now };
				}
				next();
			}, 5000 + Math.random() * 3000);
		};
		next();
		return () => clearTimeout(timer);
	});

	// A tile clicked opens its photo, ← and → the others shown then: the
	// list is kept as it was, the tiles going on changing under the viewer.
	let open = $state<number | null>(null);
	let viewing = $state.raw<GridPhoto[]>([]);
	function view(p: GridPhoto) {
		viewing = tiles.flatMap((t) => (t.now ? [t.now] : []));
		open = viewing.indexOf(p);
	}

	// A heart given here is the library's; not saved, it goes back and says so.
	let failed = $state('');
	function favorite(p: GridPhoto, on: boolean) {
		const show = (favorite: boolean) => {
			viewing = viewing.map((v) => (v.id === p.id ? { ...v, favorite } : v));
			tiles = tiles.map((t) => (t.now?.id === p.id ? { ...t, now: { ...t.now, favorite } } : t));
		};
		failed = '';
		show(on);
		mark([p], 'favorite', on).catch(() => (show(!on), (failed = text.markFailed)));
	}

	let loaded = $state(new Set<string>());
	const shown = (id: string) => (loaded = new Set(loaded).add(id));
</script>

<div class="strip">
	<div class="head">
		<span>{label}</span>
		<button class="link" onclick={() => goto(to)}>{text.seeLibrary}<Icon name="arrow-right" size={14} /></button>
	</div>
	<div class="tiles">
		{#each tiles as t, i (i)}
			{#if more || t.now}
			<button class="tile" disabled={!t.now} aria-label={t.now?.name} onclick={() => t.now && view(t.now)}>
				{#if t.was}<img src={pictureOf(t.was)} alt="" style:transform={turned(t.was)} />{/if}
				{#if t.now}
					{#key t.now.id}
						<img src={pictureOf(t.now)} alt={t.now.name} style:transform={turned(t.now)} class:in={loaded.has(t.now.id)} onload={() => shown(t.now!.id)} onerror={askAgain} />
					{/key}
				{/if}
				{#if !t.now || (!t.was && !loaded.has(t.now.id))}<span class="spin"><Icon name="arrow-repeat" size={16} /></span>{/if}
			</button>
			{/if}
		{/each}
	</div>
</div>
<!-- Seen, and given a heart: the library is where a photo is edited. -->
{#if open !== null}<Viewer photos={viewing} bind:index={open} editable={false} {failed} onfavorite={favorite} />{/if}

<style>
	.strip {
		width: 100%;
		display: flex;
		flex-direction: column;
		gap: var(--space-12);
		margin-top: var(--space-8);
	}
	.head {
		display: flex;
		justify-content: space-between;
		font-size: var(--text-callout);
		color: var(--muted);
	}
	.link {
		display: inline-flex;
		align-items: center;
		gap: var(--space-6);
		color: var(--accent);
		font-weight: var(--weight-semibold);
		font-size: var(--text-callout);
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(6, 1fr);
		gap: var(--space-8);
	}
	.tile {
		position: relative;
		aspect-ratio: 1;
		border-radius: var(--radius-6);
		overflow: hidden;
		background: var(--line);
		display: grid;
		place-items: center;
		color: var(--faint);
	}
	.tile:enabled {
		cursor: pointer;
	}
	.tile img {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	/* The newer photo, over the one it replaces, fades in once loaded. */
	.tile img + img,
	.tile img:only-of-type {
		opacity: 0;
		transition: opacity var(--motion-ambient) var(--ease-out);
	}
	.tile img.in {
		opacity: 1;
	}
	.spin {
		display: grid;
	}
</style>
