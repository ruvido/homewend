<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- ED9: a preset on the photos picked, each keeping its crop. What each was
     comes back, for Undo. -->
<script lang="ts">
	import { adjustPhotos, getSettings, photosIn, type GridPhoto, type Preset, type Shown, type Undo } from '#lib/api.js';
	import { text } from '#lib/strings.js';
	import Choices from './Choices.svelte';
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

<Dialog title={text.applyPresetTo(photosIn(photos))} oncancel={() => busy || onclose()}>
	{#if presets.length}
		<Choices label={text.presets} items={presets.map((p) => ({ key: p.id, label: p.name }))} chosen={picked?.id ?? ''} onpick={(k) => (picked = presets.find((p) => p.id === k))} />
	{:else if !failed}<p class="none">{text.noPresets}</p>{/if}
	{#if failed}<p class="failed">{failed}</p>{/if}
	{#snippet actions()}
		<SecondaryButton disabled={busy} onclick={() => onclose()}>{text.cancel}</SecondaryButton>
		<PrimaryButton disabled={busy || !picked} onclick={apply}>{text.apply}</PrimaryButton>
	{/snippet}
</Dialog>

<style>
	.none {
		color: var(--muted);
	}
</style>
