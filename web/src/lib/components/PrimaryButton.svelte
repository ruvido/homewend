<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	// danger: the action destroys, in err.
	let { small = false, onclick, disabled = false, danger = false, children }: { small?: boolean; onclick?: () => void; disabled?: boolean; danger?: boolean; children: Snippet } = $props();
</script>

<button {onclick} {disabled} class:small class:danger>{@render children()}</button>

<style>
	/* The secondary button's size: the two stand side by side, and one
	   takes the other's place (Pause, Resume). */
	button {
		height: 44px;
		padding: 0 20px;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 8px;
		border-radius: 12px;
		background: var(--action);
		color: var(--on-action);
		box-shadow: inset 0 0 0 1px #00000026;
		font-size: var(--text-body);
		font-weight: var(--weight-medium);
		white-space: nowrap;
	}
	/* The secondary's small size. */
	.small {
		height: var(--size-control);
		padding: 0 var(--control-pad-x);
		border-radius: var(--radius-control);
		font-size: var(--text-callout);
	}
	button.danger {
		background: var(--err);
	}
	button:hover:not(:disabled) {
		filter: brightness(1.06);
	}
	/* Greyed when it cannot be done now: the screen says why. */
	button:disabled {
		opacity: 0.4;
		cursor: default;
	}
</style>
