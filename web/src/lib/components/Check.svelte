<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The design system's checkbox, as drawn: what it stands in is the control,
     and says its state. some: a part of what it stands for. -->
<script lang="ts">
	import Icon from './Icon.svelte';

	let { on = false, some = false }: { on?: boolean; some?: boolean } = $props();
</script>

<span class="check" class:on={on || some}>
	{#if on}<Icon name="check-lg" size={12} />{:else if some}<Icon name="dash-lg" size={12} />{/if}
</span>

<style>
	.check {
		width: var(--size-icon-sm);
		height: var(--size-icon-sm);
		flex-shrink: 0;
		display: grid;
		place-items: center;
		border-radius: var(--radius-4);
		border: var(--size-stroke) solid var(--faint);
		color: var(--on-accent);
	}
	.check.on {
		border: 0;
		background: var(--accent);
	}
</style>
