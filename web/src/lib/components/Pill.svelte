<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The design system's Pill, the only pill: a word in its tone on the
     tone's soft ground, on one line; a spinner or an icon, sized here, may
     lead it. -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	let { tone, children }: { tone: 'ok' | 'warn' | 'err' | 'accent' | 'neutral' | 'photos' | 'videos' | 'app' | 'takeout' | 'lightroom'; children: Snippet } = $props();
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
	/* What a thing is, not how it goes: the full colour, the disk's legend's. */
	.photos,
	.videos {
		color: var(--on-action);
	}
	.photos {
		background: var(--storage-photos);
	}
	.videos {
		background: var(--storage-videos);
	}
	/* Each app its own; one with none, Aperture's. */
	.app,
	.lightroom {
		color: var(--on-chip);
	}
	.app {
		background: var(--app-aperture);
	}
	.takeout {
		background: var(--app-takeout);
		color: var(--on-action);
	}
	.lightroom {
		background: var(--app-lightroom);
	}
	.neutral {
		background: var(--app-project);
		color: var(--on-action);
	}
</style>
