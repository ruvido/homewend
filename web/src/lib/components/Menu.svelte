<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The window's one menu, as macOS draws one: a right click's, whose arrow
     touches the end of the row it is for, its first item on the row's centre
     line, or a toolbar button's pull-down, under it; a photo's opens at the
     pointer. -->
<script module lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import type { IconName } from '#lib/icons.js';
	import { text } from '#lib/strings.js';

	/** A row, or a hairline between groups of rows. Once any row has a
	 *  check (on or off), every row keeps the column for it. */
	export type MenuItem =
		| {
				label: string;
				icon?: IconName;
				check?: boolean;
				/** Said after the label, in grey: "not saved". */
				detail?: string;
				danger?: boolean;
				/** Its key, at the row's end: "⌘C". */
				trailing?: string;
				/** Shown, greyed: what this screen offers, not for what it is on. */
				disabled?: boolean;
				run: () => void | Promise<void>;
		  }
		| { separator: true }
		/** A heading over the rows that follow: "Recent". */
		| { section: string };

	/** A folder's two items: open it, copy its path. The path may be asked
	 *  of the engine only when an item is chosen. */
	export function folderItems(path: string | (() => Promise<string>)): MenuItem[] {
		const where = async () => (typeof path === 'string' ? path : path());
		return [
			{
				icon: 'folder2-open',
				label: text.openInFolder,
				run: async () => window.shell?.openFolder(await where())
			},
			{
				icon: 'copy',
				label: text.copyFolderPath,
				run: async () => navigator.clipboard.writeText(await where())
			}
		];
	}
</script>

<script lang="ts">
	import { untrack } from 'svelte';
	import { ms, pop, swap } from '#lib/motion.js';
	let {
		items,
		find,
		anchor,
		pulldown = false,
		at,
		grow = false,
		onclose
	}: {
		items: MenuItem[];
		/** A search field on top, its placeholder: the rows are items(query),
		 *  typing goes there, and Return picks the first row found; with
		 *  nothing typed, none. */
		find?: { placeholder: string; items: (query: string) => MenuItem[] };
		/** What opened it, a row, a tile or a button: the arrow touches its
		 *  end, the keyboard goes back to it when the menu closes, and a
		 *  button that pops it up (aria-haspopup) closes it when pressed again. */
		anchor: Element;
		/** A toolbar button's pull-down: under the button, its left edge on
		 *  the button's, with no arrow. */
		pulldown?: boolean;
		/** Opened at the pointer, as a photo's: its corner there, no arrow,
		 *  kept inside the window. */
		at?: { x: number; y: number };
		/** It fades and grows from where it opens, rather than appear at once. */
		grow?: boolean;
		onclose: () => void;
	} = $props();
	let query = $state('');
	let field = $state<HTMLInputElement>();
	const rows = $derived(find ? find.items(query) : items);

	// Kept here: while the menu fades out its parent's anchor is gone already.
	let opener = $state.raw(untrack(() => anchor));
	$effect.pre(() => {
		opener = anchor;
	});
	const box = $derived(opener.getBoundingClientRect());
	let innerWidth = $state(Infinity);
	let width = $state(0);
	let height = $state(0);
	// The first row's centre from the menu's top, measured: the arrow points
	// from there, and that is the line put on the row's centre.
	let first = $state(0);
	// Where the window ends, the menu opens to the left of its row instead.
	let arrow = $state(0);
	const flip = $derived(box.right + arrow + width > innerWidth);
	const checks = $derived(rows.some((i) => 'check' in i && i.check !== undefined));

	let bubble = $state<HTMLElement>();
	$effect(() => {
		if (!bubble) return;
		const row = bubble.querySelector('button');
		if (row) first = bubble.clientTop + row.offsetTop + row.offsetHeight / 2;
		// The arrow sticks out half its diagonal: its box is turned 45°.
		arrow = parseFloat(getComputedStyle(bubble, '::before').width) / Math.SQRT2 || 0;
		// It takes the keyboard, with no row lit until a key or the pointer
		// picks one, as a menu opened by a click; its search field, if any.
		(field ?? bubble).focus({ preventScroll: true });
	});
	// A button that pops the menu up (aria-haspopup) is not outside: pressed
	// again, it closes it itself. A row or a tile that opened it is outside,
	// as any other click.
	const outside = (target: EventTarget | null) =>
		!bubble?.contains(target as Node) &&
		!(opener.hasAttribute('aria-haspopup') && opener.contains(target as Node));
	// Its opener gone from the page, a row read again or scrolled away, the
	// menu goes too, rather than point at nothing.
	$effect(() => {
		const gone = new MutationObserver(() => !opener.isConnected && onclose());
		gone.observe(document.body, { childList: true, subtree: true });
		return () => gone.disconnect();
	});

	const buttons = () => [...(bubble?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])];
	// The arrows walk the rows, round from the last to the first.
	function step(by: number) {
		const all = buttons();
		const i = all.indexOf(document.activeElement as HTMLButtonElement);
		// With none of them lit, down starts at the first, up at the last.
		const next = i < 0 ? (by > 0 ? 0 : all.length - 1) : (i + by + all.length) % all.length;
		all[next]?.focus();
	}
	// A letter typed lights the next row that starts with it.
	function jump(letter: string) {
		const all = buttons();
		const from = all.indexOf(document.activeElement as HTMLButtonElement);
		const order = [...all.slice(from + 1), ...all.slice(0, from + 1)];
		order.find((b) => b.textContent?.trim().toLowerCase().startsWith(letter))?.focus();
	}
	// Closed by the keyboard or by a choice, the keyboard goes back to what
	// opened it; where the person scrolled to stays.
	function back() {
		onclose();
		(opener as HTMLElement).focus({ preventScroll: true });
	}

	// The row picked flashes once, then the menu fades and it runs.
	let picked = $state(-1);
	function pick(item: Extract<MenuItem, { run: unknown }>, i: number) {
		if (picked >= 0) return;
		picked = i;
		setTimeout(() => {
			back();
			// What an item could not do, it says itself where it can; the rest is not left unhandled.
			Promise.resolve()
				.then(item.run)
				.catch(() => {});
		}, ms('motion-fast'));
	}
</script>

<svelte:window
	bind:innerWidth
	onkeydown={(e) => {
		// Fading out, the keys are no longer its.
		if (bubble?.inert || picked >= 0) return;
		if (e.key === 'Escape' || (e.key === 'Tab' && bubble?.contains(document.activeElement))) {
			e.preventDefault();
			back();
		} else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			step(e.key === 'ArrowDown' ? 1 : -1);
		} else if (e.key === 'Enter' && document.activeElement === field) {
			e.preventDefault();
			if (!query.trim()) return;
			const first = rows.findIndex((i) => 'run' in i && !i.disabled);
			if (first >= 0) pick(rows[first] as Extract<MenuItem, { run: unknown }>, first);
		} else if (field && e.key !== ' ') {
			// Typed anywhere in it, a letter goes to the search.
			if (e.key.length === 1 && !e.metaKey && !e.ctrlKey) field.focus();
		} else if (e.key.length === 1 && e.key !== ' ' && !e.metaKey && !e.ctrlKey && !e.altKey) {
			e.preventDefault();
			jump(e.key.toLowerCase());
		}
	}}
	onscrollcapture={(e) => {
		// A long menu scrolls itself; anything else scrolling closes it.
		if (bubble?.contains(e.target as Node)) return;
		if (bubble?.contains(document.activeElement)) back();
		else onclose();
	}}
	onresize={onclose}
	onmousedown={(e) => picked < 0 && outside(e.target) && onclose()}
/>

<!-- It appears at once, as macOS menus do, and fades out. -->
<div
	bind:this={bubble}
	bind:offsetWidth={width}
	bind:offsetHeight={height}
	in:pop={{ fast: true, still: !grow }}
	out:swap={{ leaving: true }}
	class="menu"
	class:arrow={!pulldown && !at}
	class:flip={!pulldown && !at && flip}
	style:--tip="{first}px"
	style:left={at ? `min(${at.x}px, calc(100vw - ${width}px - var(--space-8)))` : pulldown ? `min(${box.left}px, calc(100vw - ${width}px - var(--space-8)))` : `${flip ? box.left - arrow - width : box.right + arrow}px`}
	style:top={at ? `max(var(--space-8), min(${at.y}px, calc(100vh - ${height}px - var(--space-8))))` : pulldown ? `calc(${box.bottom}px + var(--space-4))` : `${box.top + box.height / 2 - first}px`}
	style:transform-origin={!pulldown && !at ? `${flip ? 'right' : 'left'} ${first}px` : 'top left'}
	style:max-height={pulldown ? `calc(100vh - ${box.bottom}px - var(--space-4) - var(--space-8))` : undefined}
	role="menu"
	tabindex="-1"
	onpointerleave={() => picked < 0 && bubble?.focus({ preventScroll: true })}
>
	{#if find}
		<input class="field" type="search" placeholder={find.placeholder} aria-label={find.placeholder} bind:value={query} bind:this={field} />
	{/if}
	{#each rows as item, i (i)}
		{#if 'separator' in item}
			<hr />
		{:else if 'section' in item}
			<h3>{item.section}</h3>
		{:else}
			<button
				role={checks ? 'menuitemradio' : 'menuitem'}
				aria-checked={checks ? !!item.check : undefined}
				class:danger={item.danger}
				class:flash={picked === i}
				disabled={item.disabled}
				onpointermove={(e) => picked < 0 && e.currentTarget.focus({ preventScroll: true })}
				onclick={() => pick(item, i)}
			>
				{#if checks}<span class="check">{#if item.check}<Icon name="check-lg" />{/if}</span>{/if}
				{#if item.icon}<Icon name={item.icon} />{/if}
				<span class="label">{item.label}{#if item.detail}<small>{item.detail}</small>{/if}</span>
				{#if item.trailing}<span class="trailing">{item.trailing}</span>{/if}
			</button>
		{/if}
	{/each}
</div>

<style>
	.menu {
		position: fixed;
		/* Over the editor (31), under a dialog (40). */
		z-index: 35;
		min-width: var(--size-menu);
		width: max-content;
		padding: var(--space-4);
		display: flex;
		flex-direction: column;
		overflow-y: auto;
		overscroll-behavior: contain;
		background: var(--raised);
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-8);
		box-shadow: var(--shadow-menu);
		outline: none;
	}
	/* The arrow: a square turned, its tip on the row's end. */
	.arrow::before {
		content: '';
		position: absolute;
		left: calc(-1 * var(--space-6));
		top: calc(var(--tip) - var(--space-6) - var(--size-hairline));
		width: var(--space-12);
		height: var(--space-12);
		box-sizing: border-box;
		background: var(--raised);
		border-left: var(--size-hairline) solid var(--border);
		border-bottom: var(--size-hairline) solid var(--border);
		transform: rotate(45deg);
	}
	.flip::before {
		left: auto;
		right: calc(-1 * var(--space-6));
		transform: rotate(225deg);
	}
	/* The scroll a long menu needs clips the arrow: a long one is a pull-down. */
	.arrow {
		overflow: visible;
	}
	button {
		flex-shrink: 0;
		height: var(--size-menu-item);
		display: flex;
		align-items: center;
		gap: var(--space-8);
		padding: 0 var(--space-8);
		border-radius: var(--radius-4);
		color: var(--fg);
		font-size: var(--text-body);
		line-height: var(--lh-body);
		text-align: left;
		outline: none;
		transition: none;
	}
	button :global(svg) {
		flex-shrink: 0;
		color: var(--muted);
	}
	.check {
		width: var(--size-icon-sm);
		flex-shrink: 0;
		display: grid;
		place-items: center;
	}
	.check :global(svg) {
		color: var(--accent);
	}
	.label {
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: baseline;
		gap: var(--space-8);
		white-space: nowrap;
	}
	.trailing {
		margin-left: auto;
		padding-left: var(--space-24);
		color: var(--muted);
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	button:disabled,
	button:disabled :global(svg),
	button:disabled .trailing {
		color: var(--faint);
	}
	small {
		color: var(--muted);
		font-size: var(--text-callout);
	}
	/* The row under the pointer or the keys takes the system's selection grey;
	   the check stays in the accent. */
	button:focus {
		background: var(--state-pressed);
	}
	button:focus > :global(svg) {
		color: var(--fg);
	}
	.danger,
	.danger :global(svg) {
		color: var(--err);
	}
	.danger:focus {
		background: var(--err-soft);
	}
	/* The row picked flashes once before the menu fades. */
	.flash {
		animation: flash var(--motion-fast) steps(2, jump-none);
	}
	@keyframes flash {
		50% {
			background: transparent;
		}
	}
	/* The search over an album's rows (AL2b). */
	.field {
		flex-shrink: 0;
		margin-bottom: var(--space-4);
	}
	h3 {
		flex-shrink: 0;
		padding: var(--space-4) var(--space-8);
		color: var(--muted);
		font-size: var(--text-footnote);
		line-height: var(--lh-footnote);
		font-weight: var(--weight-semibold);
	}
	hr {
		margin: var(--space-4) var(--space-8);
		border: 0;
		border-top: var(--size-hairline) solid var(--line);
	}
	@media (prefers-reduced-motion: reduce) {
		.flash {
			animation: none;
		}
	}
</style>
