<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- A line that says a thing is done, at the bottom of the window for a few
     seconds, as a snackbar in Google Photos: nothing to answer, nothing
     kept. app.toast holds it; say() puts one up. -->
<script lang="ts">
	import Icon from './Icon.svelte';
	import { app } from '#lib/app.svelte.js';
	import { rise } from '#lib/motion.js';
</script>

<div class="place" aria-live="polite">
	{#if app.toast}
		{#key app.toast.at}
			<p in:rise out:rise={{ leaving: true }}><Icon name="check-circle" size={16} />{app.toast.text}</p>
		{/key}
	{/if}
</div>

<style>
	.place {
		position: fixed;
		left: 0;
		right: 0;
		bottom: var(--space-24);
		display: grid;
		justify-items: center;
		pointer-events: none;
		z-index: 10;
	}
	.place > * {
		grid-area: 1 / 1;
	}
	p {
		display: flex;
		align-items: center;
		gap: var(--space-8);
		margin: 0;
		padding: var(--space-8) var(--space-16);
		border-radius: var(--radius-full);
		background: var(--material);
		backdrop-filter: blur(var(--size-blur));
		box-shadow: var(--shadow-menu);
		color: var(--fg);
		font-size: var(--text-body);
		line-height: var(--lh-body);
	}
	p :global(svg) {
		color: var(--ok);
	}
</style>
