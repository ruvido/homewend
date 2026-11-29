<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The editor's panel, after Photomator's: it floats over the photo's
     place, under the toolbar, on the translucent material. Its sections
     scroll; its foot stays at the bottom. -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	let { children, foot }: { children: Snippet; foot?: Snippet } = $props();
</script>

<aside>
	<div class="sections">{@render children()}</div>
	{#if foot}<div class="foot">{@render foot()}</div>{/if}
</aside>

<style>
	aside {
		position: absolute;
		z-index: 2;
		top: var(--size-toolbar);
		right: var(--space-8);
		bottom: var(--space-8);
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
	}
	.sections {
		flex: 1;
		min-height: 0;
		overflow-x: hidden;
		overflow-y: auto;
		/* Thin and quiet, as the system's overlay scrollbars. */
		scrollbar-width: thin;
		scrollbar-color: var(--field) transparent;
	}
	.foot {
		padding: var(--space-12) var(--space-16) var(--space-16);
		display: flex;
		flex-direction: column;
		gap: var(--space-12);
		border-top: var(--size-hairline) solid var(--line);
	}
</style>
