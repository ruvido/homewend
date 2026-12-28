<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- A step's buttons, on every step in the same place: at the window's foot
     whatever the scroll, the way back at the left, the way on at the right,
     what there is to say between them. -->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import SecondaryButton from './SecondaryButton.svelte';
	import Icon from './Icon.svelte';
	import { text } from '#lib/strings.js';

	let {
		onback,
		hint = '',
		err = false,
		element = $bindable(),
		children
	}: { onback?: () => void; hint?: string; err?: boolean; element?: HTMLElement; children?: Snippet } = $props();
</script>

<div class="foot" bind:this={element}>
	{#if onback}<SecondaryButton onclick={onback}><Icon name="arrow-left" size={16} />{text.back}</SecondaryButton>{/if}
	<span class:err aria-live="polite">{hint}</span>
	{@render children?.()}
</div>

<style>
	/* Past the page's padding, which would leave what scrolls showing under
	   it, and its ground and line drawn out to the page's sides, which clip
	   them. */
	.foot {
		align-self: stretch;
		position: sticky;
		bottom: calc(-1 * var(--page-foot));
		z-index: 1;
		margin-top: auto;
		margin-bottom: calc(-1 * var(--page-foot));
		padding: var(--space-16) 0;
		box-shadow: 0 0 0 100vmax var(--bg);
		clip-path: inset(0 -100vmax);
		border-top: var(--size-hairline) solid;
		border-image: linear-gradient(var(--line) 0 0) 1 0 0 / var(--size-hairline) 0 0 / 0 100vmax;
		display: flex;
		align-items: center;
		gap: var(--space-16);
		background: var(--bg);
	}
	span {
		flex: 1;
		text-align: right;
		font-size: var(--text-callout);
		color: var(--muted);
	}
	.err {
		color: var(--err);
	}
</style>
