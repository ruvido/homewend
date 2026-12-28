<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<script lang="ts">
	import GoogleG from './GoogleG.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { text } from '#lib/strings.js';

	let {
		onclick,
		waiting = false,
		disabled = false
	}: {
		onclick?: () => void;
		/** Its own sign-in is open in the browser. */
		waiting?: boolean;
		/** Another sign-in is open: one at a time. */
		disabled?: boolean;
	} = $props();
</script>

<!-- Google's "G" as Google's sign-in branding draws it, on a white tile. -->
<!-- While the browser is open the button says so and takes no more clicks:
     a second one would open a second window. -->
<button aria-busy={waiting} disabled={disabled && !waiting} onclick={() => !waiting && onclick?.()}>
	<span class="tile">
		<svg width="20" height="20" viewBox="0 0 48 48" aria-hidden="true">
			<GoogleG />
		</svg>
	</span>
	{waiting ? text.signInWaiting : text.signInButton}
	{#if waiting}<span class="spin"><Icon name="arrow-repeat" size={18} /></span>{/if}
</button>

<style>
	/* The primary button, with Google's tile in it. */
	/* Not pressable while another sign-in is open, as a native button shows it. */
	button:disabled {
		opacity: 0.5;
	}
	button {
		height: 44px;
		padding: 0 var(--space-20) 0 var(--space-4);
		display: inline-flex;
		align-items: center;
		gap: var(--space-12);
		border-radius: var(--radius-12);
		background: var(--action);
		color: var(--on-action);
		box-shadow: inset 0 0 0 1px #00000026;
		font-size: var(--text-body);
		font-weight: var(--weight-medium);
		white-space: nowrap;
	}
	button:hover {
		filter: brightness(1.06);
	}
	button[aria-busy='true'] {
		cursor: default;
		filter: none;
	}
	.spin {
		display: grid;
		margin-left: -4px;
	}
	.tile {
		width: 36px;
		height: 36px;
		display: grid;
		place-items: center;
		border-radius: var(--radius-8);
		background: #ffffff;
	}
</style>
