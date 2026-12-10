<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- ED9: a preset on the photos picked, each keeping its crop. What each was
     comes back, for Undo. -->
<script lang="ts">
	import { adjustPhotos, getSettings, photosIn, type GridPhoto, type Preset, type Shown, type Undo } from '#lib/api.js';
	import { text } from '#lib/strings.js';
	import Dialog from './Dialog.svelte';
	import PrimaryButton from './PrimaryButton.svelte';
	import SecondaryButton from './SecondaryButton.svelte';

	let { photos, onclose }: { photos: GridPhoto[]; onclose: (done?: { name: string; undo: Undo; shown: Shown[] }) => void } = $props();
	let presets = $state<Preset[]>([]);
	let picked = $state<Preset>();
	let busy = $state(false);
	let failed = $state('');
	getSettings()
		.then((s) => ((presets = s.presets ?? []), (picked = presets[0])))
		.catch(() => (failed = text.presetsNotRead));
	async function apply() {
		if (!picked) return;
		busy = true;
		try {
			const { undo, shown } = await adjustPhotos(photos, picked.adjust);
			onclose({ name: picked.name, undo, shown });
		} catch {
			failed = text.notSaved;
		} finally {
			busy = false;
		}
	}
</script>

<Dialog title={text.applyPresetTo(photosIn(photos))} oncancel={() => onclose()}>
	{#if presets.length === 0 && !failed}<p class="none">{text.noPresets}</p>{/if}
	<div class="presets" role="radiogroup">
		{#each presets as p (p.id)}
			<button role="radio" aria-checked={picked?.id === p.id} onclick={() => (picked = p)}>{p.name}</button>
		{/each}
	</div>
	{#if failed}<p class="failed">{failed}</p>{/if}
	{#snippet actions()}
		<SecondaryButton onclick={() => onclose()}>{text.cancel}</SecondaryButton>
		<PrimaryButton disabled={busy || !picked} onclick={apply}>{text.apply}</PrimaryButton>
	{/snippet}
</Dialog>

<style>
	.presets {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	button {
		height: var(--size-row-single);
		padding: 0 var(--space-12);
		border-radius: var(--radius-8);
		text-align: left;
		color: var(--fg);
		font-size: var(--text-body);
		transition: background var(--motion-fast) var(--ease-out);
	}
	button[aria-checked='true'] {
		background: var(--accent-soft);
		color: var(--accent);
		font-weight: var(--weight-semibold);
	}
	.none {
		color: var(--muted);
	}
	.failed {
		color: var(--err);
		font-size: var(--text-callout);
	}
</style>
