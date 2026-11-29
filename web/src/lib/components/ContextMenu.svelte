<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- B1's menu: one bubble whose arrow touches the end of the row it is for,
     its first item on the row's centre line. Ours, the same on every system. -->
<script module lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import type { IconName } from '#lib/icons.js';
	import { text } from '#lib/strings.js';

	export type MenuItem = { icon: IconName; label: string; run: () => void | Promise<void> };

	/** A folder's two items, or a photo's: open it, copy its path. The path
	 *  may be asked of the engine only when an item is chosen. */
	export function folderItems(path: string | (() => Promise<string>), file = false): MenuItem[] {
		const where = async () => (typeof path === 'string' ? path : path());
		return [
			{
				icon: 'folder2-open',
				label: text.openInFolder,
				// A photo's folder opens with the photo picked in it.
				run: async () => {
					const p = await where();
					if (file) window.shell?.showInFolder(p);
					else window.shell?.openFolder(p);
				}
			},
			{
				icon: 'copy',
				label: text.copyFolderPath,
				// The folder's path, as the item says, also for a photo.
				run: async () => {
					const p = await where();
					await navigator.clipboard.writeText(file ? p.replace(/[\\/][^\\/]*$/, '') : p);
				}
			}
		];
	}
</script>

<script lang="ts">
	import { untrack } from 'svelte';
	import { swap } from '#lib/motion.js';
	let {
		items,
		anchor,
		below = false,
		onclose
	}: {
		items: MenuItem[];
		/** What opened it, a row, a tile or a button: the bubble's arrow touches
		 *  its end, the keyboard goes back to it when the menu closes, and a
		 *  button that pops it up (aria-haspopup) closes it when pressed again. */
		anchor: Element;
		/** A toolbar button's pull-down, as Photos for macOS has them: under
		 *  the button, its right edge on the button's, with no arrow. */
		below?: boolean;
		onclose: () => void;
	} = $props();

	// Placed where its opener is as it opens, and again if another opener
	// takes its place. Where the window ends, the bubble opens to the left of
	// the opener instead.
	const WIDTH = 208;
	// Kept here: while the menu fades out its parent's anchor is gone already.
	let opener = $state.raw(untrack(() => anchor));
	$effect.pre(() => {
		opener = anchor;
	});
	const at = $derived(opener.getBoundingClientRect());
	const x = $derived(at.right);
	const y = $derived(at.top + at.height / 2);
	let innerWidth = $state(Infinity);
	const flip = $derived(x + 7 + WIDTH > innerWidth);

	let bubble = $state<HTMLElement>();

	// As a native menu: it takes the keyboard when it opens, the arrows move
	// through it, and Escape or Tab closes it and gives the keyboard back to
	// what opened it; a click anywhere else closes it.
	$effect(() => {
		bubble?.querySelector('button')?.focus();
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

	// The arrows walk the items, round from the last to the first.
	function step(by: number) {
		const buttons = [...(bubble?.querySelectorAll('button') ?? [])];
		const at = buttons.indexOf(document.activeElement as HTMLButtonElement);
		// With none of them focused, down starts at the first, up at the last.
		const next = at < 0 ? (by > 0 ? 0 : buttons.length - 1) : (at + by + buttons.length) % buttons.length;
		buttons[next]?.focus();
	}
	// Closed by the keyboard or by a choice, the keyboard goes back to what
	// opened it.
	function back() {
		onclose();
		// Where the person scrolled to stays: the opener gets the keyboard, not
		// the view.
		(opener as HTMLElement).focus({ preventScroll: true });
	}

	async function pick(item: MenuItem) {
		back();
		await item.run();
	}
</script>

<svelte:window
	bind:innerWidth
	onkeydown={(e) => {
		// Fading out, the keys are no longer its.
		if (bubble?.inert) return;
		if (e.key === 'Escape' || (e.key === 'Tab' && bubble?.contains(document.activeElement))) {
			e.preventDefault();
			back();
		} else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			step(e.key === 'ArrowDown' ? 1 : -1);
		}
	}}
	onscrollcapture={(e) => {
		// A long menu scrolls itself; anything else scrolling closes it.
		if (bubble?.contains(e.target as Node)) return;
		if (bubble?.contains(document.activeElement)) back();
		else onclose();
	}}
	onresize={onclose}
	onmousedown={(e) => outside(e.target) && onclose()}
/>

<!-- Placed where its row was: whatever scrolls, or a window resized, closes
     it rather than leave it pointing at another place, and gives the
     keyboard back if it had it. -->
<!-- 8px padding, 32px items: the first item's centre is 24px below the top. -->
<div
	bind:this={bubble}
	in:swap
	out:swap={{ leaving: true }}
	class="menu" class:flip class:below style:left="{below ? at.right - WIDTH : flip ? at.left - 7 - WIDTH : x + 7}px" style:top={below ? `calc(${at.bottom}px + var(--space-8))` : `${y - 24}px`} style:max-height={below ? `calc(100vh - ${at.bottom}px - 2 * var(--space-8))` : undefined} role="menu">
	{#each items as item, i (i)}
		<button role="menuitem" onclick={() => pick(item)}><Icon name={item.icon} size={16} />{item.label}</button>
	{/each}
</div>

<style>
	.menu {
		position: fixed;
		/* Over the editor (31), under a dialog (40). */
		z-index: 35;
		width: 208px;
		padding: 8px;
		display: flex;
		flex-direction: column;
		box-sizing: border-box;
		overflow-y: auto;
		overscroll-behavior: contain;
		background: var(--surface);
		border: 1px solid var(--border);
		border-radius: 8px;
		box-shadow:
			0 12px 40px #0a0a1a14,
			0 2px 6px #0a0a1a12;
	}
	/* The arrow: a square turned, its tip on the row's end. */
	.menu::before {
		content: '';
		position: absolute;
		left: -6px;
		top: 18px;
		width: 11px;
		height: 11px;
		background: var(--surface);
		border-left: 1px solid var(--border);
		border-bottom: 1px solid var(--border);
		transform: rotate(45deg);
	}
	.below::before {
		display: none;
	}
	.flip::before {
		left: auto;
		right: -6px;
		transform: rotate(225deg);
	}
	button {
		position: relative;
		height: 32px;
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 0 8px;
		border-radius: 4px;
		color: var(--fg);
		font-size: var(--text-body);
		text-align: left;
	}
	button :global(svg) {
		color: var(--muted);
	}
	button:hover {
		background: var(--accent-soft);
		color: var(--accent);
	}
	button:hover :global(svg) {
		color: var(--accent);
	}
</style>
