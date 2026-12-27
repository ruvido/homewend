<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The photos, by month, newest first. Only the rows on screen exist: the
     grid has to scroll through hundreds of thousands of tiles. -->
<script module lang="ts">
	// The pictures drawn lately, kept as the browser decoded them: a tile that
	// comes back to the screen has its own at once, not empty and faded in.
	// shortcut: the last 1,000, ten screens; some 10 MB of files, and what of
	// them the browser keeps decoded. Raised if going back further ever shows.
	const KEPT = 1000;
	const kept = new Map<string, HTMLImageElement>();
	function keep(src: string) {
		// One of its own: the tile's would hold the whole tile with it.
		const img = kept.get(src) ?? Object.assign(new Image(), { src });
		kept.delete(src);
		kept.set(src, img);
		if (kept.size > KEPT) kept.delete(kept.keys().next().value!);
	}
	// Said once, as the tile comes: one loading now fades in to the end.
	function shown(img: HTMLImageElement) {
		if (kept.has(img.src)) img.classList.add('in', 'known');
		else img.decoding = 'async';
	}
</script>

<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { askAgain } from '#lib/retry.js';
	import { tick, untrack, type Snippet } from 'svelte';
	import { createSubscriber } from 'svelte/reactivity';
	import { copiesOf, pictureOf, turned, type GridPhoto } from '#lib/api.js';
	import Menu, { type MenuItem } from './Menu.svelte';
	import { Opener } from '#lib/menu.svelte.js';
	import { dragOut } from '#lib/photos.js';
	import { colourOf, initials } from '#lib/library.js';
	import { glide, px, swap } from '#lib/motion.js';
	import { text } from '#lib/strings.js';

	let {
		photos,
		header,
		onopen,
		selected,
		onselect,
		withYear = true,
		view,
		settled = true,
		leaving,
		menu
	}: {
		photos: GridPhoto[];
		header?: Snippet;
		onopen?: (index: number) => void;
		/** The photos picked (K1): while there are some, a click picks too. */
		selected?: Set<string>;
		/** A photo picked or let go; range: with Shift, from the last one. */
		onselect?: (index: number, range: boolean) => void;
		/** On a year's page the months need no year. */
		withYear?: boolean;
		/** What chose these photos: another, and the grid starts again at its top. */
		view?: unknown;
		/** The list is whole: what comes after has arrived, what comes before is still being read. */
		settled?: boolean;
		/** Tiles fading out before they leave the list: taken out of an album (AL4b). */
		leaving?: Set<string>;
		/** The right-click's menu for these tiles: the selection, or the one tile. */
		menu?: (tiles: GridPhoto[]) => MenuItem[];
	} = $props();

	// The design's tile: at least 104px, as many columns as fit, gap 8.
	const MIN_TILE = 104;
	const GAP = px('space-8');
	const MONTH = px('space-40'); // a month's heading, with the space above it
	// Pixels drawn beyond the screen: a flick covers more than a screen in a
	// frame, and where it is going no tile may be missing.
	const AHEAD = 2400;
	const BEHIND = 600;

	let width = $state(0);
	let height = $state(0);
	let scrollTop = $state(0);
	let down = $state(true);
	let headerHeight = $state(0);

	// A photo's menu, at the pointer (GV3, GV4): on a tile picked, for all
	// those picked; on another, for it alone, marked while the menu is open.
	const opener = new Opener<{ items: MenuItem[]; at: { x: number; y: number } }>();
	const menuOn = $derived(opener.menu?.anchor.dataset.id);
	// A tile picked stands for all those picked; another, for itself.
	const withPicked = (p: GridPhoto) => (selected?.has(p.id) ? photos.filter((x) => selected.has(x.id)) : [p]);
	function context(e: MouseEvent) {
		const on = (e.target as Element).closest<HTMLElement>('.tile');
		const p = photoAt(e);
		if (!on || !p || !menu) return;
		const items = menu(withPicked(p));
		if (items.length) opener.open(e, async () => ({ items, at: { x: e.clientX, y: e.clientY } }), on);
	}

	// The tile under the pointer. Each tile shown watches only its own id,
	// so the pointer crossing from one to the next wakes those two tiles,
	// not every tile shown.
	let over = '';
	const watching = new Map<string, { subscribe: () => void; update?: () => void }>();
	function isOver(id: string) {
		let w = watching.get(id);
		if (!w) {
			const made: { subscribe: () => void; update?: () => void } = {
				subscribe: createSubscriber((update) => {
					made.update = update;
					return () => watching.get(id) === made && watching.delete(id);
				})
			};
			watching.set(id, (w = made));
		}
		w.subscribe();
		return over === id;
	}
	function setOver(id: string) {
		if (id === over) return;
		const was = over;
		over = id;
		watching.get(was)?.update?.();
		watching.get(id)?.update?.();
	}
	const selecting = $derived(!!selected && selected.size > 0);
	// A click opens the photo; on its circle, or while picking, or with
	// Shift, Ctrl or ⌘ as in any desktop grid, it picks it instead.
	const idAt = (e: Event) => (e.target as Element).closest<HTMLElement>('.tile')?.dataset.id ?? '';
	const photoAt = (e: Event) => {
		const id = idAt(e);
		return id ? photos.find((p) => p.id === id) : undefined;
	};
	function click(e: MouseEvent) {
		const id = idAt(e);
		if (!id) return;
		const i = photos.findIndex((p) => p.id === id);
		if (onselect && (selecting || e.shiftKey || e.ctrlKey || e.metaKey || (e.target as Element).closest('.pick'))) onselect(i, e.shiftKey);
		else onopen?.(i);
	}

	// The arrows take the keyboard from tile to tile, up and down to the
	// nearest in the row above or below, across the months; Enter or Space
	// opens the photo, as the tile is a button; with Shift they pick as they go.
	function arrows(e: KeyboardEvent) {
		const id = idAt(e);
		if (!id || e.altKey || e.ctrlKey || e.metaKey) return;
		const across = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
		const down = { ArrowUp: -1, ArrowDown: 1 }[e.key];
		if (!across && !down) return;
		const i = photos.findIndex((p) => p.id === id);
		const rows = layout.rows.filter((r): r is Extract<Row, { kind: 'photos' }> => r.kind === 'photos');
		const r = rows.findIndex((x) => x.items.some((p) => p.id === id));
		const col = rows[r].items.findIndex((p) => p.id === id);
		let to: GridPhoto | undefined;
		if (across) to = photos[i + across];
		else {
			const items = rows[r + down!]?.items;
			to = items?.[Math.min(col, items.length - 1)];
		}
		e.preventDefault();
		if (!to) return;
		scroller.querySelector<HTMLElement>(`.tile[data-id="${CSS.escape(to.id)}"]`)?.focus();
		if (!e.shiftKey || !onselect) return;
		// The range starts where the keyboard was.
		if (!selected?.has(id)) onselect(i, false);
		onselect(photos.indexOf(to), true);
	}

	// Whose a photo of two libraries is (W2): the letter, once a person.
	const letters = new Map<string, string>();
	function letterOf(profile: string) {
		let letter = letters.get(profile);
		if (letter === undefined) letters.set(profile, (letter = initials(profile)));
		return letter;
	}

	const cols = $derived(Math.max(1, Math.floor((width + GAP) / (MIN_TILE + GAP))));
	const tile = $derived(width > 0 ? (width - GAP * (cols - 1)) / cols : MIN_TILE);

	type Row =
		| { kind: 'month'; label: string; count: number; top: number }
		| { kind: 'photos'; items: GridPhoto[]; top: number };

	const monthName = $derived(
		new Intl.DateTimeFormat('en', withYear ? { month: 'long', year: 'numeric', timeZone: 'UTC' } : { month: 'long', timeZone: 'UTC' })
	);

	// Its month, "2026-11", as its date begins: named once per heading.
	// A photo of a year alone is under the year, after its months.
	const monthOf = (p: GridPhoto) => p.taken?.slice(0, p.guessed === 'year' ? 4 : 7) ?? '';

	const layout = $derived.by(() => {
		const rows: Row[] = [];
		let top = 0;
		let i = 0;
		while (i < photos.length) {
			const month = monthOf(photos[i]);
			const label = !month ? text.noDate : month.length === 4 ? text.yearDayUnknown(month) : monthName.format(new Date(photos[i].taken!));
			let j = i;
			while (j < photos.length && monthOf(photos[j]) === month) j++;
			rows.push({ kind: 'month', label, count: j - i, top });
			top += MONTH;
			for (let k = i; k < j; k += cols) {
				rows.push({ kind: 'photos', items: photos.slice(k, Math.min(k + cols, j)), top });
				top += tile + GAP;
			}
			i = j;
		}
		return { rows, total: top };
	});

	// The rows on screen: found by halving, not by walking the list. What is
	// drawn follows the first and the last of them, so a scroll within a row
	// draws nothing, and one past it only the rows that come and go.
	function rowAt(y: number): number {
		let lo = 0;
		let hi = layout.rows.length;
		while (lo < hi) {
			const mid = (lo + hi) >> 1;
			if (layout.rows[mid].top + MONTH + tile < y) lo = mid + 1;
			else hi = mid;
		}
		return lo;
	}
	const at = $derived(scrollTop - headerHeight);
	const first = $derived(rowAt(at - (down ? BEHIND : AHEAD)));
	const last = $derived(rowAt(at + height + (down ? AHEAD : BEHIND)));
	const visible = $derived(layout.rows.slice(first, last + 1));
	// The photos come again with some new (a phone's backup): the new ones
	// fade in slowly, and the photo at the top of the screen stays where it
	// is, nothing moving under the finger. At the very top the new ones show.
	let scroller: HTMLElement;
	let drawn: { rows: Row[]; total: number } = { rows: [], total: 0 };
	let before: GridPhoto[] = [];
	let arrived = $state(new Set<string>());
	$effect(() => {
		drawn = layout;
	});
	// Where each tile and month heading drawn is, as seen, by its id or its
	// label; one still sliding is then put in its place. All are read before
	// any moves: one layout, not one a tile.
	function places() {
		const at = new Map<string, { el: HTMLElement; r: DOMRect }>();
		for (const el of scroller.querySelectorAll<HTMLElement>('.tile, h3')) {
			at.set(el.dataset.id ?? el.dataset.month!, { el, r: el.getBoundingClientRect() });
			// Its glide only: the CSS's own fades (a tile arriving) go on.
			for (const a of el.getAnimations()) if (!(a instanceof CSSTransition || a instanceof CSSAnimation)) a.cancel();
		}
		return at;
	}
	// Each of them on screen, before or now, slides from where it was.
	function closeUp(from: ReturnType<typeof places>) {
		const box = scroller.getBoundingClientRect();
		const seen = (r: DOMRect) => r.bottom > box.top && r.top < box.bottom;
		for (const [key, { el, r }] of places()) {
			const was = from.get(key)?.r;
			if (was && (seen(was) || seen(r))) glide(el, was.left - r.left, was.top - r.top);
		}
	}
	let viewed: unknown = undefined;
	let wasSettled = false;
	$effect.pre(() => {
		const now = photos;
		const by = view;
		const whole = settled;
		untrack(() => {
			const was = before;
			before = now;
			const reading = !wasSettled;
			wasSettled = whole;
			if (by !== viewed) {
				// Other photos of the same library: none of them arrived.
				viewed = by;
				arrived = new Set();
				if (scroller) scroller.scrollTop = 0;
				return;
			}
			if (reading || was.length === 0 || now === was || was.every((p, i) => now[i] === p || now[i]?.id === p.id)) return;
			const known = new Set(was.map((p) => p.id));
			arrived = new Set(now.filter((p) => !known.has(p.id)).map((p) => p.id));
			// Photos taken out or come back (Undo, a backup): what is on screen
			// slides to its place, closing up or making room.
			const from = scroller && now.length !== was.length ? places() : null;
			let anchored: (() => void) | undefined;
			const top = scroller ? scroller.scrollTop - headerHeight : 0;
			const row = scroller?.scrollTop ? drawn.rows.find((r) => r.kind === 'photos' && r.top + tile > top) : undefined;
			if (row?.kind === 'photos') {
				const id = row.items[0].id;
				const offset = row.top - top;
				anchored = () => {
					const moved = layout.rows.find((r) => r.kind === 'photos' && r.items.some((p) => p.id === id));
					if (moved) scroller.scrollTop = moved.top - offset + headerHeight;
				};
			}
			if (anchored || from)
				tick().then(() => {
					anchored?.();
					if (from) closeUp(from);
				});
		});
	});
</script>

<div
	class="scroller"
	bind:this={scroller}
	bind:clientHeight={height}
	onscroll={(e) => {
		const to = e.currentTarget.scrollTop;
		if (to !== scrollTop) down = to > scrollTop || to === 0;
		scrollTop = to;
	}}
>
	<div class="head" bind:clientHeight={headerHeight}>{@render header?.()}</div>
	<!-- One listener for them all: a tile is as little as it can be. -->
	<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
	<div
		class="grid"
		bind:clientWidth={width}
		style:height="{layout.total}px"
		style:--cols={cols}
		style:--tile="{tile}px"
		onpointerover={(e) => setOver(idAt(e))}
		onpointerleave={(e) => {
			// A finger leaves before its click: the circle stays to be hit.
			if (e.pointerType !== 'touch') setOver('');
		}}
		onclick={click}
		onkeydown={arrows}
		oncontextmenu={context}
		ondragstart={(e) => {
			const p = photoAt(e);
			// A tile picked carries those picked with it, to an album.
			if (p) dragOut(e, p, copiesOf(withPicked(p)));
		}}
		onloadcapture={(e) => {
			const img = e.target as HTMLImageElement;
			img.classList.add('in');
			keep(img.src);
		}}
		onerrorcapture={askAgain}
	>
		{#each visible as row (row.top)}
			{#if row.kind === 'month'}
				<h3 data-month={row.label} style:transform="translateY({row.top}px)">
					{row.label} <span>{row.count.toLocaleString('en')}</span>
				</h3>
			{/if}
		{/each}
		<!-- A row comes and goes whole: its tiles need no place of their own. -->
		{#each visible as row (row.top)}
			{#if row.kind === 'photos'}
				<div class="row" style:transform="translateY({row.top}px)">
					{#each row.items as p (p.id)}
						<button
							class="tile"
							class:on={selected?.has(p.id) || menuOn === p.id}
							class:arrived={arrived.has(p.id)}
							class:leaving={leaving?.has(p.id)}
							data-id={p.id}
							draggable={!!window.shell}
						>
							<img
								src={pictureOf(p)}
								alt={p.name}
								style:transform={turned(p)}
								use:shown
							/>
							{#if p.video || p.raw || p.copies}
								<!-- Few have any: one thing to ask of every tile. -->
								<span class="corner">
									{#if p.video}<span class="video"><Icon name="play-fill" size={14} /></span>{/if}
									{#if p.raw}<span class="raw">{text.raw}</span>{/if}
									<!-- W2: whose copies it stands for, overlapped. -->
									{#if p.copies}<span class="owners">{#each p.copies as c (c.id)}<span class="avatar" style:background={colourOf(c.of ?? 0)} title={c.profile}>{letterOf(c.profile)}</span>{/each}</span>{/if}
								</span>
							{/if}
							<!-- A copy, and an edited photo: icon only, top right (canvas CP1). -->
							{#if p.copy || p.edit || p.newer}
								<span class="marks" in:swap>{#if p.copy}<Icon name="copy" size={14} />{/if}{#if p.edit || p.newer}<Icon name="sliders" size={14} />{/if}</span>
							{/if}
							<!-- A heart, bottom left (GV1); where a missing file's badge is, none. -->
							{#if p.favorite && !p.missing}
								<span class="heart" in:swap out:swap={{ leaving: true }}><Icon name="heart-fill" size={14} /></span>
							{/if}
							{#if p.missing}<span class="gone" title={text.missingFile}><Icon name="file-earmark-x" size={14} /></span>{/if}
							<!-- Only where it can be seen: a tile is as little as it can be. -->
							{#if onselect && (selecting || isOver(p.id))}
								<span class="pick" in:swap>{#if selected?.has(p.id)}<Icon name="check-circle" size={20} />{:else}<Icon name="circle" size={20} />{/if}</span>
							{/if}
						</button>
					{/each}
				</div>
			{/if}
		{/each}
	</div>
</div>
{#if opener.menu}<Menu items={opener.menu.items} at={opener.menu.at} anchor={opener.menu.anchor} onclose={opener.close} />{/if}

<style>
	/* Its own ground: one the compositor scrolls by itself. */
	.scroller {
		height: 100%;
		background: var(--bg);
		will-change: scroll-position;
		overflow-y: auto;
		padding: 0 var(--space-40) var(--space-40);
	}
	.grid {
		position: relative;
	}
	h3,
	.row {
		position: absolute;
		top: 0;
		left: 0;
	}
	.row {
		display: grid;
		grid-template-columns: repeat(var(--cols), var(--tile));
		grid-auto-rows: var(--tile);
		gap: var(--space-8);
		contain: layout style;
	}
	h3 {
		height: var(--space-40);
		padding-top: 16px;
		font-size: var(--text-body);
		font-weight: var(--weight-semibold);
		color: var(--fg);
		white-space: nowrap;
	}
	h3 span {
		margin-left: 8px;
		font-size: var(--text-callout);
		font-weight: var(--weight-regular);
		color: var(--faint);
	}
	.tile {
		position: relative;
		contain: strict;
		border-radius: var(--radius-6);
		overflow: hidden;
		background: var(--line);
	}
	.tile.leaving {
		opacity: 0;
		transition: opacity var(--motion-fast) var(--ease-in);
	}
	/* Its ring inside: the tile clips whatever is drawn outside it. */
	.tile:focus-visible {
		outline-offset: calc(-1 * var(--size-focus));
	}
	img {
		width: 100%;
		height: 100%;
		object-fit: cover;
		display: block;
		opacity: 0;
		transition:
			opacity var(--motion-base) var(--ease-out),
			scale var(--motion-fast) var(--ease-out);
	}
	img:global(.in) {
		opacity: 1;
	}
	/* Seen before: no fading in again. */
	img:global(.known) {
		transition: scale var(--motion-fast) var(--ease-out);
	}
	/* A photo that has just arrived in the library fades in slowly. */
	.arrived img:not(:global(.known)) {
		transition-duration: var(--motion-ambient), var(--motion-fast);
	}
	.corner {
		position: absolute;
		right: var(--space-6);
		bottom: var(--space-6);
		display: flex;
		align-items: center;
		gap: var(--space-6);
	}
	.video {
		display: grid;
		color: var(--on-photo);
	}
	.owners {
		display: flex;
	}
	/* The design system's tile marks (GV1): an icon in its shadow, RAW on its scrim. */
	.video,
	.heart,
	.marks,
	.pick {
		filter: drop-shadow(0 0 var(--space-2) var(--scrim)) drop-shadow(0 var(--size-hairline) var(--space-2) var(--scrim));
	}
	.heart {
		position: absolute;
		left: var(--space-6);
		bottom: var(--space-6);
		display: grid;
		color: var(--on-photo);
	}
	.raw {
		padding: 0 var(--space-4);
		border-radius: var(--radius-4);
		background: var(--scrim-photo-mid);
		color: var(--on-photo);
		font-size: var(--text-footnote);
		line-height: var(--lh-footnote);
		font-weight: var(--weight-bold);
		letter-spacing: var(--tracking-caps);
	}
	.marks {
		position: absolute;
		top: var(--space-6);
		right: var(--space-6);
		display: flex;
		gap: var(--space-4);
		color: var(--on-photo);
	}
	.owners .avatar {
		width: var(--space-20);
		height: var(--space-20);
		box-shadow: 0 0 0 var(--space-2) var(--bg);
	}
	.owners .avatar + .avatar {
		margin-left: calc(-1 * var(--space-6));
	}
	/* Picking (K1): the circle shows on a tile under the pointer, on every
	   tile once one is picked; a picked one shrinks in an accent frame. */
	.pick {
		position: absolute;
		top: var(--space-8);
		left: var(--space-8);
		display: grid;
		color: var(--on-photo);
	}
	.tile.on {
		background: var(--accent-soft);
	}
	.tile.on img {
		scale: 0.84;
		border-radius: var(--radius-6);
	}
	.tile.on .pick {
		color: var(--accent);
		background: var(--bg);
		border-radius: var(--radius-full);
		filter: none;
	}
	/* A photo whose file is gone: its thumbnail faded, and a badge. */
	.tile:has(.gone) img:global(.in) {
		opacity: 0.35;
		filter: grayscale(1);
	}
	.gone {
		position: absolute;
		left: var(--space-6);
		bottom: var(--space-6);
		width: var(--space-24);
		height: var(--space-24);
		display: grid;
		place-items: center;
		border-radius: var(--radius-full);
		background: var(--surface);
		border: 1px solid var(--border);
		color: var(--warn);
	}
	:global(.narrow) .scroller {
		padding: 0 var(--space-24) var(--space-24);
	}
</style>
