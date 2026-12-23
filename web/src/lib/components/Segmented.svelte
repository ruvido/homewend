<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- macOS's segmented control: two to four choices that switch what shows,
     the chosen one raised. An option's icon stands before its label, or alone
     with iconOnly, carrying its title as its name. -->
<script lang="ts" generics="T extends string">
	import Icon from './Icon.svelte';
	import type { IconName } from '#lib/icons.js';

	let {
		options,
		selected = $bindable(),
		iconOnly = false,
		fill = false,
		label
	}: {
		options: { value: T; label: string; icon?: IconName; title?: string }[];
		selected: T;
		iconOnly?: boolean;
		/** As wide as its place, the choices alike. */
		fill?: boolean;
		/** The group's name, for a reader of the screen. */
		label?: string;
	} = $props();

	// ← → move the choice, as a native one.
	function key(e: KeyboardEvent) {
		const by = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
		if (!by) return;
		e.preventDefault();
		e.stopPropagation();
		const i = options.findIndex((o) => o.value === selected);
		selected = options[(i + by + options.length) % options.length].value;
	}
</script>

<div class:fill role="tablist" tabindex="0" aria-label={label} onkeydown={key}>
	{#each options as o (o.value)}
		<button
			role="tab"
			tabindex="-1"
			class:only={iconOnly}
			aria-selected={o.value === selected}
			aria-label={iconOnly ? o.label : undefined}
			title={o.title ?? o.label}
			onclick={() => (selected = o.value)}
		>
			{#if o.icon}<Icon name={o.icon} />{/if}{#if !iconOnly}{o.label}{/if}
		</button>
	{/each}
</div>

<style>
	div {
		height: var(--size-control);
		padding: var(--space-2);
		display: flex;
		gap: var(--space-2);
		flex-shrink: 0;
		border-radius: var(--radius-8);
		background: var(--state-hover);
	}
	div:focus-visible {
		outline: var(--size-focus) solid var(--accent);
		outline-offset: var(--space-2);
	}
	button {
		min-width: 0;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: var(--space-6);
		padding: 0 var(--space-8);
		border-radius: var(--radius-6);
		color: var(--text);
		font-size: var(--text-body);
		line-height: var(--lh-body);
		font-weight: var(--weight-medium);
	}
	.fill button {
		flex: 1 1 0;
	}
	.only {
		width: var(--size-control);
		padding: 0;
	}
	button:not([aria-selected='true']):hover {
		background: var(--state-hover);
		color: var(--fg);
	}
	button[aria-selected='true'] {
		background: var(--raised);
		color: var(--fg);
		font-weight: var(--weight-semibold);
		box-shadow: inset 0 0 0 var(--size-hairline) var(--border);
	}
</style>
