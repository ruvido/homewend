<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The design system's Choices: one row an option, lit on hover, the chosen
     one pressed and ticked; the ring moves as another is picked. -->
<script lang="ts">
	import Icon from './Icon.svelte';
	import type { IconName } from '#lib/icons.js';

	type Choice = { key: string; label: string; detail?: string; aside?: string; note?: string; icon?: IconName };
	let { items, chosen, label, onpick }: { items: Choice[]; chosen: string; label: string; onpick: (key: string) => void } = $props();
</script>

<div class="choices" role="listbox" aria-label={label}>
	{#each items as c (c.key)}
		<button role="option" aria-selected={chosen === c.key} class:on={chosen === c.key} onclick={() => onpick(c.key)}>
			{#if c.icon}<span class="icon"><Icon name={c.icon} size={16} /></span>{/if}
			<span class="text"><b>{c.label}</b>{#if c.detail}<small>{c.detail}</small>{/if}</span>
			{#if c.aside}<span class="aside">{c.aside}{#if c.note}<small>{` ${c.note}`}</small>{/if}</span>{/if}
			<span class="check">{#if chosen === c.key}<Icon name="check-lg" size={16} />{/if}</span>
		</button>
	{/each}
</div>

<style>
	.choices {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	button {
		display: flex;
		align-items: center;
		gap: var(--space-12);
		padding: var(--space-6) var(--space-8);
		border-radius: var(--radius-8);
		color: var(--text);
		text-align: left;
	}
	button:hover {
		background: var(--state-hover);
		color: var(--fg);
	}
	button.on {
		background: var(--state-pressed);
		color: var(--fg);
	}
	.icon {
		display: grid;
		color: var(--muted);
	}
	.text {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	b {
		font-weight: var(--weight-regular);
	}
	.on b {
		font-weight: var(--weight-semibold);
	}
	small {
		font-size: var(--text-callout);
		line-height: var(--lh-callout);
		font-weight: var(--weight-regular);
		color: var(--muted);
	}
	.aside {
		font-weight: var(--weight-semibold);
		white-space: nowrap;
	}
	.check {
		width: var(--size-icon-sm);
		display: grid;
		color: var(--fg);
	}
</style>
