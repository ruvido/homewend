<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- Presets as pictures to pick from, in a strip: each the photo with the
     preset on it, and its name. The one on takes the selection grey and a
     ring, as Photomator rings the preset that is on. -->
<script lang="ts">
	let {
		items,
		selected,
		onpick,
		onmenu
	}: {
		/** src: the picture, missing while it is drawn. */
		items: { id: string; label: string; src?: string }[];
		selected: string;
		onpick: (id: string) => void;
		/** A right click on one: its menu. */
		onmenu?: (e: MouseEvent, id: string) => void;
	} = $props();
</script>

<div role="listbox">
	{#each items as it (it.id)}
		<button
			role="option"
			aria-selected={it.id === selected}
			onclick={() => onpick(it.id)}
			oncontextmenu={onmenu && ((e) => (e.preventDefault(), onmenu(e, it.id)))}
		>
			{#if it.src}<img src={it.src} alt="" />{:else}<i></i>{/if}
			<span>{it.label}</span>
		</button>
	{/each}
</div>

<style>
	div {
		display: flex;
		gap: var(--space-8);
		min-width: 0;
		overflow-x: auto;
		scrollbar-width: none;
	}
	button {
		width: calc(var(--size-action) + var(--space-8));
		flex-shrink: 0;
		display: flex;
		flex-direction: column;
		align-items: stretch;
		gap: var(--space-6);
		padding: var(--space-4);
		border-radius: var(--radius-8);
		color: var(--text);
		font-size: var(--text-callout);
		line-height: var(--lh-callout);
		text-align: center;
	}
	img,
	i {
		width: var(--size-action);
		height: var(--size-action);
		border-radius: var(--radius-6);
		object-fit: cover;
		background: var(--field);
	}
	button:hover {
		background: var(--state-hover);
		color: var(--fg);
	}
	button[aria-selected='true'] {
		background: var(--state-pressed);
		color: var(--fg);
		font-weight: var(--weight-semibold);
	}
	button[aria-selected='true'] img,
	button[aria-selected='true'] i {
		outline: var(--size-focus) solid var(--fg);
		outline-offset: var(--space-2);
	}
</style>
