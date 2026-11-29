<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The editor's panel, after Photomator's: it floats over the photo's
     place, under the toolbar, on the translucent material. Its sections
     scroll; its foot follows the last one. -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	let { children, foot }: { children: Snippet; foot?: Snippet } = $props();

	// Its height follows what it holds, as a number, so a change of tool or
	// a section folding glides instead of jumping.
	let listH = $state(0);
	let footH = $state(0);
</script>

<aside style:height={listH ? `calc(${listH + footH}px + 2 * var(--size-hairline))` : undefined}>
	<div class="sections"><div bind:offsetHeight={listH}>{@render children()}</div></div>
	{#if foot}<div class="foot" bind:offsetHeight={footH}>{@render foot()}</div>{/if}
</aside>

<style>
	aside {
		position: absolute;
		z-index: 2;
		top: var(--size-toolbar);
		right: var(--space-8);
		/* As tall as what it holds, Reset right under the last section; a
		   long one stops above the window's edge and scrolls. */
		max-height: calc(100% - var(--size-toolbar) - var(--space-8));
		width: var(--size-panel-editor);
		display: flex;
		flex-direction: column;
		overflow: hidden;
		background: var(--material);
		backdrop-filter: blur(var(--size-blur));
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-12);
		box-shadow: var(--shadow-menu);
		color: var(--text);
		transition: height var(--motion-base) var(--ease-out);
	}
	@media (prefers-reduced-motion: reduce) {
		aside {
			transition: none;
		}
	}
	.sections {
		min-height: 0;
		overflow-x: hidden;
		overflow-y: auto;
		/* Thin and quiet, as the system's overlay scrollbars. */
		scrollbar-width: thin;
		scrollbar-color: var(--field) transparent;
	}
	.foot {
		flex: none;
		padding: var(--space-12) var(--space-16) var(--space-16);
		display: flex;
		flex-direction: column;
		gap: var(--space-12);
		border-top: var(--size-hairline) solid var(--line);
	}
</style>
