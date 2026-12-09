<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The design system's Pill: a short label on its tone's soft ground, on one
     line (an offer's end, a plan's best value). -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	let { tone, children }: { tone: 'accent' | 'warn'; children: Snippet } = $props();
</script>

<span class="pill {tone}">{@render children()}</span>

<style>
	.pill {
		flex-shrink: 0;
		align-self: flex-start;
		height: var(--size-control-sm);
		padding: 0 var(--control-pad-x-sm);
		display: inline-flex;
		align-items: center;
		gap: var(--space-8);
		border-radius: var(--radius-full);
		font-size: var(--text-callout);
		font-weight: var(--weight-semibold);
		white-space: nowrap;
	}
	.accent {
		background: var(--accent-soft);
		color: var(--accent);
	}
	.warn {
		background: var(--warn-soft);
		color: var(--warn);
	}
</style>
