<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The first opening: the folder the photos go in. One is proposed; nothing
     is made or kept before the button. -->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import Opening from '#lib/components/Opening.svelte';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import SecondaryButton from '#lib/components/SecondaryButton.svelte';
	import Titlebar from '#lib/components/Titlebar.svelte';
	import Welcome from '#lib/components/Welcome.svelte';
	import { getPlace, putLibrary, type LibraryPlace } from '#lib/api.js';
	import { bytes } from '#lib/format.js';
	import { reveal, swap } from '#lib/motion.js';
	import { text } from '#lib/strings.js';

	let place = $state<LibraryPlace | null>(null);
	let refused = $state(false);
	let busy = $state(false);
	const closed = $derived(refused || !place?.writable);

	onMount(() => look());
	async function look(dir?: string) {
		place = await getPlace(dir);
		refused = false;
	}
	async function change() {
		const picked = await window.shell?.chooseFolder(place?.dir ?? '');
		if (picked) await look(picked);
	}
	async function start(dir: string) {
		busy = true;
		try {
			await putLibrary(dir);
			goto('/library', { replaceState: true });
		} catch {
			refused = true;
		} finally {
			busy = false;
		}
	}

	/** What to know of the folder before it is taken. */
	const note = $derived(!place ? '' : closed ? text.placeRefused(place.dir) : place.library ? text.placeLibrary : place.apart ? text.placeApart(place.dir) : '');
</script>

{#if place}
	{@const { dir, free, library } = place}
	<div class="window">
		<Titlebar menu={false} bringIn={false} />
		<Welcome title={text.firstTitle} lead={text.firstLead} call={text.libraryFolder}>
			{#snippet about()}
				<div class="stack">
					{#key dir}
						<p in:swap out:swap={{ leaving: true }}>
							<span class="path">{dir}</span>
							{#if free}<span class="free">{text.free(bytes(free))}</span>{/if}
						</p>
					{/key}
				</div>
			{/snippet}
			{#snippet actions()}
				{#if window.shell}<SecondaryButton onclick={change}>{text.change}</SecondaryButton>{/if}
				<PrimaryButton disabled={closed || busy} onclick={() => start(dir)}>{library ? text.placeOpen : text.placeCreate}</PrimaryButton>
			{/snippet}
			{#snippet foot()}
				<div aria-live="polite">
					{#if note}{#key note}<p class="note" class:err={closed} in:reveal out:reveal={{ leaving: true }}>{note}</p>{/key}{/if}
				</div>
			{/snippet}
		</Welcome>
	</div>
{:else}
	<Opening />
{/if}

<style>
	.window {
		height: 100%;
		display: flex;
		flex-direction: column;
	}
	.window > :global(main) {
		min-height: 0;
	}
	.stack {
		display: grid;
	}
	.stack p {
		grid-area: 1 / 1;
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.path {
		font-family: var(--font-mono);
		overflow-wrap: anywhere;
		user-select: text;
	}
	.free {
		font-size: var(--text-callout);
		color: var(--ok);
	}
	.note {
		padding-top: var(--space-16);
		line-height: 1.5;
		color: var(--muted);
	}
	.err {
		color: var(--err);
	}
</style>
