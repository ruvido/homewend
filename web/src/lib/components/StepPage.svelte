<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- One step of a download from Google: its title, what it asks, its
     buttons. Every step is this page, so that nothing moves between two. -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	let { title, lead = '', foot, children }: { title: string; lead?: string; foot?: Snippet; children?: Snippet } = $props();
</script>

<div class="page">
	<div class="head">
		<h1>{title}</h1>
		{#if lead}<p>{lead}</p>{/if}
	</div>
	{@render children?.()}
	{@render foot?.()}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		--page-foot: var(--space-40);
		padding: var(--space-32) var(--space-40) var(--page-foot);
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-24);
	}
	.head {
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
	}
	h1 {
		font-size: var(--text-display);
		font-weight: var(--weight-bold);
		color: var(--fg);
	}
	p {
		max-width: var(--size-lead);
		line-height: 1.5;
		color: var(--muted);
	}
</style>
