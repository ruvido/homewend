<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- One section of the panel, with Photomator's header: the name, on the
     sliders' edge, which folds it (its chevron shows at the right under the
     pointer), then its own small controls (Reset, Auto). Folded, it says
     what it holds. -->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';
	import { reveal } from '#lib/motion.js';

	let {
		title,
		open = $bindable(true),
		collapsible = true,
		summary,
		actions,
		children
	}: {
		title: string;
		open?: boolean;
		/** false: always open, no chevron. */
		collapsible?: boolean;
		/** Said in the header while folded: "2 set". */
		summary?: string;
		actions?: Snippet;
		children: Snippet;
	} = $props();
</script>

<section>
	<div class="head">
		{#if collapsible}
			<button class="title" aria-expanded={open} onclick={() => (open = !open)}>
				<span class="name">{title}</span>
				{#if !open && summary}<small>{summary}</small>{/if}
				<span class="chevron" class:open><Icon name="chevron-right" size={12} /></span>
			</button>
		{:else}
			<h3 class="title">{title}</h3>
		{/if}
		{@render actions?.()}
	</div>
	{#if open || !collapsible}
		<div class="body" in:reveal out:reveal={{ leaving: true }}>{@render children()}</div>
	{/if}
</section>

<style>
	section:not(:first-child) {
		border-top: var(--size-hairline) solid var(--line);
	}
	.head {
		padding: var(--space-8) var(--space-16) var(--space-4) var(--space-8);
		display: flex;
		align-items: center;
		gap: var(--space-4);
	}
	.title {
		flex: 1;
		min-width: 0;
		height: var(--size-control);
		display: flex;
		align-items: center;
		gap: var(--space-6);
		padding: 0 var(--space-8);
		border-radius: var(--radius-6);
		color: var(--fg);
		font-size: var(--text-body);
		line-height: var(--lh-body);
		font-weight: var(--weight-semibold);
		text-align: left;
	}
	.chevron {
		display: grid;
		color: var(--muted);
		visibility: hidden;
		transition: rotate var(--motion-base) var(--ease-out);
	}
	.chevron.open {
		rotate: 90deg;
	}
	.head:hover .chevron,
	.title:focus-visible .chevron {
		visibility: visible;
	}
	.name {
		flex: 1;
		min-width: 0;
	}
	small {
		color: var(--muted);
		font-size: var(--text-callout);
		font-weight: var(--weight-regular);
	}
	.body {
		padding: 0 var(--space-16) var(--space-16);
		display: flex;
		flex-direction: column;
		gap: var(--space-12);
	}
	@media (prefers-reduced-motion: reduce) {
		.chevron {
			transition: none;
		}
	}
</style>
