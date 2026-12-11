<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The design system's Pill, the only pill: a state in a word, a dot and a
     label in its tone on the tone's soft ground, on one line. Without the dot
     it names a thing (the source being imported); a spinner or an icon may
     lead it instead. -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	let { tone, dot = true, children }: { tone: 'ok' | 'warn' | 'err' | 'accent' | 'neutral'; dot?: boolean; children: Snippet } = $props();
</script>

<span class="pill {tone}">{#if dot}<span class="dot"></span>{/if}{@render children()}</span>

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
	.dot {
		width: var(--size-dot);
		height: var(--size-dot);
		border-radius: var(--radius-full);
		background: currentColor;
	}
	.pill :global(svg) {
		width: var(--icon-control-sm);
		height: var(--icon-control-sm);
	}
	.ok {
		background: var(--ok-soft);
		color: var(--ok);
	}
	.warn {
		background: var(--warn-soft);
		color: var(--warn);
	}
	.err {
		background: var(--err-soft);
		color: var(--err);
	}
	.accent {
		background: var(--accent-soft);
		color: var(--accent);
	}
	.neutral {
		background: var(--soft);
		color: var(--muted);
	}
</style>
