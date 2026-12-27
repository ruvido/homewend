<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- A page before the first photo: the mark, a title, and one box: what to do now,
     its buttons at the right. -->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { IconName } from '#lib/icons.js';
	import Icon from './Icon.svelte';
	import Mark from './Mark.svelte';

	let {
		title,
		lead,
		call,
		about,
		actions,
		foot,
		points
	}: {
		title: string;
		lead?: string;
		/** The box, one row: its title and what is under it, or three points in their place; its buttons at the right; below, what there may be to say. */
		call?: string;
		about?: Snippet;
		actions: Snippet;
		foot?: Snippet;
		points?: readonly { icon: IconName; title: string; desc: string }[];
	} = $props();
</script>

<main>
	<div class="intro">
		<Mark size={48} />
		<h1>{title}</h1>
		{#if lead}<p class="lead">{lead}</p>{/if}
	</div>
	<section>
		<div class="ask">
			{#if points}
				<ul>
					{#each points as p (p.title)}
						<li>
							<span class="glyph"><Icon name={p.icon} size={20} /></span>
							<div>
								<h3>{p.title}</h3>
								<p>{p.desc}</p>
							</div>
						</li>
					{/each}
				</ul>
			{:else}
				<div class="about">
					<h2>{call}</h2>
					{@render about?.()}
				</div>
			{/if}
			{@render actions()}
		</div>
		{@render foot?.()}
	</section>
</main>

<style>
	main {
		flex: 1;
		min-height: 100%;
		overflow: auto;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: safe center;
		gap: var(--space-40);
		padding: calc(2 * var(--space-40));
	}
	/* A laptop's 768 lines leave less than the design's 800: the margins
	   give way before anything has to scroll. */
	@media (max-height: 760px) {
		main {
			padding: var(--space-40);
		}
	}
	.intro,
	section {
		width: var(--size-column);
		max-width: 100%;
	}
	.intro {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: var(--space-16);
		text-align: center;
	}
	/* The page sits a little above the middle. */
	main::after {
		content: '';
		height: var(--space-24);
	}
	.intro > :global(:first-child) {
		margin-bottom: var(--space-8);
	}
	h1 {
		font-size: var(--text-hero);
		line-height: var(--lh-hero);
		font-weight: var(--weight-bold);
		letter-spacing: var(--tracking-hero);
		color: var(--fg);
		white-space: pre-line;
	}
	.lead {
		font-size: var(--text-title-2);
		line-height: 1.5;
		color: var(--muted);
		text-wrap: balance;
	}
	section {
		padding: var(--space-32) var(--space-40);
		background: var(--soft);
		border: 1px solid var(--border);
		border-radius: var(--radius-16);
	}
	.ask {
		display: flex;
		align-items: center;
		gap: var(--space-12);
	}
	.about {
		flex: 1;
		min-width: 0;
		margin-right: var(--space-12);
		color: var(--muted);
	}
	ul {
		flex: 1;
		min-width: 0;
		margin-right: var(--space-12);
		padding: 0;
		list-style: none;
		display: flex;
		gap: var(--space-24);
	}
	li {
		flex: 1;
		display: flex;
		gap: var(--space-12);
		color: var(--accent);
	}
	.glyph {
		width: var(--size-icon-lg);
		flex-shrink: 0;
		display: flex;
		justify-content: center;
	}
	h3 {
		font-size: var(--text-body);
		font-weight: var(--weight-semibold);
		color: var(--fg);
	}
	li p {
		margin-top: var(--space-4);
		font-size: var(--text-callout);
		line-height: 1.4;
		color: var(--muted);
		text-wrap: balance;
	}
	h2:not(:last-child) {
		margin-bottom: var(--space-4);
	}
	h2 {
		font-size: var(--text-title-2);
		font-weight: var(--weight-bold);
		color: var(--fg);
	}
</style>
