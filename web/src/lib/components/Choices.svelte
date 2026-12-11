<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The design system's Choices: one row an option, lit on hover, the chosen
     one pressed and ticked; the ring moves as another is picked. As cards,
     each option framed (the plans, LC1g). -->
<script lang="ts">
	import Icon from './Icon.svelte';
	import Pill from './Pill.svelte';
	import type { IconName } from '#lib/icons.js';

	/** was: the full price aside is an offer from, struck under it; badge: a pill by the label. */
	type Choice = { key: string; label: string; detail?: string; aside?: string; note?: string; was?: string; badge?: string; icon?: IconName };
	let {
		items,
		chosen,
		label,
		cards = false,
		onpick
	}: { items: Choice[]; chosen: string; label: string; cards?: boolean; onpick: (key: string) => void } = $props();
</script>

<div class="choices" class:cards role="listbox" aria-label={label}>
	{#each items as c (c.key)}
		<button role="option" aria-selected={chosen === c.key} class:on={chosen === c.key} onclick={() => onpick(c.key)}>
			{#if c.icon}<span class="icon"><Icon name={c.icon} size={16} /></span>{/if}
			<span class="text">
				<span class="label"><b>{c.label}</b>{#if c.badge}<Pill tone="accent" dot={false}>{c.badge}</Pill>{/if}</span>
				{#if c.detail}<small>{c.detail}</small>{/if}
			</span>
			{#if c.aside}
				<span class="aside">
					<span>{c.aside}{#if c.note}<small>{` ${c.note}`}</small>{/if}</span>
					{#if c.was}<s>{c.was}</s>{/if}
				</span>
			{/if}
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
	.label {
		display: flex;
		align-items: center;
		gap: var(--space-8);
		white-space: nowrap;
	}
	b {
		font-weight: var(--weight-regular);
	}
	.on b,
	.cards b {
		font-weight: var(--weight-semibold);
	}
	small,
	s {
		font-size: var(--text-callout);
		line-height: var(--lh-callout);
		font-weight: var(--weight-regular);
		color: var(--muted);
	}
	.aside {
		flex-shrink: 0;
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: var(--space-2);
		font-weight: var(--weight-semibold);
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.cards {
		gap: var(--space-8);
	}
	.cards button {
		padding: var(--space-12);
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-12);
	}
	.cards button.on {
		border-color: var(--field);
	}
	.cards .label {
		min-height: var(--size-control-sm);
	}
	.check {
		width: var(--size-icon-sm);
		display: grid;
		color: var(--fg);
	}
</style>
