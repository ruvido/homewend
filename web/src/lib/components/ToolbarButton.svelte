<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- A button of a toolbar, one weight per kind of action: primary ends the
     task (Save), secondary is the other way out or a pop-up (Cancel, Versions),
     plain is the rest. An icon alone carries its title as its name. With
     pressed it is a toggle (Original, Auto): on, the accent on accent-soft. -->
<script lang="ts">
	import Icon from './Icon.svelte';
	import type { IconName } from '#lib/icons.js';

	let {
		variant = 'plain',
		icon,
		label,
		title,
		menu = false,
		open = false,
		pressed,
		small = false,
		disabled = false,
		onclick
	}: {
		variant?: 'primary' | 'secondary' | 'plain';
		icon?: IconName;
		label?: string;
		title?: string;
		/** A pull-down: a chevron after it; open, its menu shows. */
		menu?: boolean;
		open?: boolean;
		/** A toggle's state; left out, the button is no toggle. */
		pressed?: boolean;
		small?: boolean;
		disabled?: boolean;
		onclick?: (e: MouseEvent & { currentTarget: HTMLButtonElement }) => void;
	} = $props();
	const only = $derived(!!icon && !label);
</script>

<button
	class="tb {pressed === undefined ? variant : 'toggle'}"
	class:only
	class:small
	class:open
	aria-label={only ? title : undefined}
	aria-pressed={pressed}
	aria-haspopup={menu ? 'menu' : undefined}
	aria-expanded={menu ? open : undefined}
	{title}
	{disabled}
	{onclick}
>
	{#if icon}<Icon name={icon} size={small ? 14 : 16} />{/if}{label ?? ''}{#if menu}<Icon name="chevron-down" size={12} />{/if}
</button>

<style>
	/* States are layers over the button's own fill, never new colours. */
	.tb {
		height: var(--size-control);
		padding: 0 var(--space-12);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: var(--space-6);
		flex-shrink: 0;
		border-radius: var(--radius-8);
		color: var(--fg);
		font-size: var(--text-body);
		line-height: var(--lh-body);
		font-weight: var(--weight-medium);
		white-space: nowrap;
	}
	.only {
		width: var(--size-control);
		padding: 0;
	}
	.small {
		height: var(--size-control-sm);
		padding: 0 var(--space-8);
		gap: var(--space-4);
		border-radius: var(--radius-6);
		font-size: var(--text-callout);
		line-height: var(--lh-callout);
	}
	.small.only {
		width: var(--size-control-sm);
		padding: 0;
	}
	.plain {
		color: var(--text);
	}
	.secondary,
	.toggle {
		background-color: var(--state-hover);
	}
	.primary {
		background-color: var(--accent);
		color: var(--on-accent);
		font-weight: var(--weight-semibold);
	}
	.tb:not(:disabled):hover {
		background-image: linear-gradient(var(--state-hover), var(--state-hover));
		color: var(--fg);
	}
	.tb:not(:disabled):active,
	.open {
		background-image: linear-gradient(var(--state-pressed), var(--state-pressed));
		color: var(--fg);
	}
	.primary:not(:disabled):hover,
	.primary:not(:disabled):active {
		background-image: linear-gradient(var(--state-lift), var(--state-lift));
		color: var(--on-accent);
	}
	.toggle[aria-pressed='true'],
	.toggle[aria-pressed='true']:not(:disabled):hover {
		background-color: var(--accent-soft);
		color: var(--accent);
	}
	.tb:disabled {
		background-color: transparent;
		color: var(--faint);
	}
	/* Disabled, Save keeps a fill: still the place of Save. */
	.primary:disabled {
		background-color: var(--state-pressed);
	}
	.tb:focus-visible {
		outline: var(--size-focus) solid var(--accent);
		outline-offset: var(--space-2);
	}
</style>
