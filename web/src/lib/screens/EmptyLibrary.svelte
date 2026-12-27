<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- Before the first photo arrives: Import, or the download bringing it. -->
<script lang="ts">
	import { goto } from '$app/navigation';
	import ImportSources from '#lib/components/ImportSources.svelte';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import Welcome from '#lib/components/Welcome.svelte';
	import { app, shownJob } from '#lib/app.svelte.js';
	import { text } from '#lib/strings.js';

	const points = [
		{ icon: 'sd-card', title: text.everyFile, desc: text.everyFileDesc },
		{ icon: 'images', title: text.oldLibraries, desc: text.oldLibrariesDesc },
		{ icon: 'copy', title: text.noDuplicates, desc: text.noDuplicatesDesc }
	] as const;
	const job = $derived(shownJob());
	// Its Import is the only one: the titlebar's waits.
	$effect(() => {
		app.importHere = !job;
		return () => (app.importHere = false);
	});
	let sources = $state(false);
	// The keyboard goes back to the button once the dialog closes.
	let from: Element | null;
	const ask = () => ((from = document.activeElement), (sources = true));
	const close = () => ((sources = false), from instanceof HTMLElement && from.focus());
</script>

<Welcome title={text.emptyTitle} {points}>
	{#snippet actions()}
		{#if job}
			<PrimaryButton onclick={() => goto('/bringing')}>{text.seeDownload}</PrimaryButton>
		{:else}
			<PrimaryButton onclick={ask}>{text.bringIn}</PrimaryButton>
		{/if}
	{/snippet}
</Welcome>

{#if sources}<ImportSources onclose={close} />{/if}
