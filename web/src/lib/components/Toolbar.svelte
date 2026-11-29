<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- A window's toolbar, as macOS's unified one: leading (leave, navigate),
     the title, trailing (history, then the primary action last). It never
     moves, and it clears the window buttons the system draws. -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	let { children }: { children: Snippet } = $props();
</script>

<header>{@render children()}</header>

<style>
	header {
		height: var(--size-toolbar);
		flex-shrink: 0;
		padding: 0 var(--space-16);
		/* Clear of the window buttons, at the top left on a Mac, at the top right elsewhere. */
		padding-left: calc(env(titlebar-area-x, 0px) + var(--space-16));
		padding-right: calc(100vw - env(titlebar-area-x, 0px) - env(titlebar-area-width, 100vw) + var(--space-16));
		display: flex;
		align-items: center;
		gap: var(--space-8);
		background: var(--bg);
		color: var(--fg);
	}
</style>
