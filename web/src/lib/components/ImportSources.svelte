<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- I0: Import asks where the photos are, as a sign-in asks with whom: a card
     first, then a folder, Google, an Aperture library. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import Dialog from './Dialog.svelte';
	import GoogleG from './GoogleG.svelte';
	import Icon from './Icon.svelte';
	import SecondaryButton from './SecondaryButton.svelte';
	import { app, cards, watchCards } from '#lib/app.svelte.js';
	import { swap } from '#lib/motion.js';
	import { text } from '#lib/strings.js';

	let { onclose }: { onclose: () => void } = $props();
	// A card that comes while the dialog is open takes its row; the first
	// run's pages have no sidebar to look for it.
	onMount(watchCards);
	const to = (url: string) => (onclose(), goto(url));
	// Aperture's mark is a diaphragm, drawn here: Bootstrap Icons has none.
	// Google Photos' pinwheel: four petals in Google's colours.
	const petals = [
		['#EA4335', 0],
		['#4285F4', 90],
		['#34A853', 180],
		['#FBBC05', 270]
	] as const;
</script>

<Dialog title={text.importTitle} oncancel={onclose}>
	<div class="sources">
		{#each cards.list as c (c.path)}
			<button in:swap onclick={() => to(`/import?card=${encodeURIComponent(c.path)}`)}
				><span class="tile"><Icon name="sd-card" size={20} /></span><span><b>{c.name}</b><small>{text.sourceCard}</small></span></button
			>
		{:else}
			<!-- The row a card takes when it comes: said, not pressed. -->
			<div class="row" in:swap
				><span class="tile"><Icon name="sd-card" size={20} /></span><span><b>{text.sourceCard}</b><small>{text.insertCard}</small></span></div
			>
		{/each}
		<button onclick={() => to('/import?folder')}
			><span class="tile folder"><Icon name="folder-fill" size={20} /></span><span><b>{text.sourceFolder}</b><small>{text.sourceFolderDetail}</small></span></button
		>
		<!-- No Google account yet: signing in is the way to its photos. -->
		<button onclick={() => to(app.overview?.accounts.length ? '/choose' : '/add')}
			><span class="tile google"
				><svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true"
					>{#each petals as [fill, turn] (turn)}<path {fill} transform="rotate({turn} 12 12)" d="M12 12V2a5 5 0 0 1 0 10z" />{/each}</svg
				></span
			><span><b>{text.sourceGoogle}</b><small>{text.sourceGoogleDetail}</small></span></button
		>
		<!-- Zips downloaded by hand: Google's "G", in its colours as GoogleButton
		     draws it, with a download badge in Google's blue; its arrow is white
		     on that blue in both themes, as the brand's colours do not change. -->
		<button onclick={() => to('/import?takeout')}
			><span class="tile google"
				><svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true"
					><g transform="translate(1 1) scale(0.375)"><GoogleG /></g
					><circle cx="18" cy="18" r="5.5" fill="#4285F4" stroke="var(--google-tile)" stroke-width="1.5" /><path
						d="M18 15.2v5.2M15.8 18.3l2.2 2.2 2.2-2.2"
						fill="none"
						stroke="white"
						stroke-width="1.5"
						stroke-linecap="round"
						stroke-linejoin="round"
					/></svg
				></span
			><span><b>{text.sourceTakeout}</b><small>{text.sourceTakeoutDetail}</small></span></button
		>
		<button onclick={() => to('/import?folder')}
			><span class="tile"
				><svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true"
					><circle cx="12" cy="12" r="10" /><path d="M14.31 8l5.74 9.94M9.69 8h11.48M7.38 12l5.74-9.94M9.69 16L3.95 6.06M14.31 16H2.83M16.62 12l-5.74 9.94" /></svg
				></span
			><span><b>{text.sourceAperture}</b><small>{text.sourceApertureDetail}</small></span></button
		>
	</div>
	{#snippet actions()}
		<SecondaryButton onclick={onclose}>{text.cancel}</SecondaryButton>
	{/snippet}
</Dialog>

<style>
	.sources {
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
	}
	button,
	.row {
		display: flex;
		align-items: center;
		gap: var(--space-16);
		min-height: var(--size-row);
		padding: var(--space-8) var(--space-16);
		border: 1px solid var(--border);
		border-radius: var(--radius-12);
		background: var(--surface);
		color: var(--fg);
		font: inherit;
		text-align: left;
	}
	button {
		cursor: pointer;
		transition: background var(--motion-fast) var(--ease-out);
	}
	button:hover {
		background: var(--state-hover);
	}
	button:focus-visible {
		outline: var(--size-focus) solid var(--accent);
		outline-offset: var(--space-2);
	}
	.tile {
		width: var(--size-icon-tile);
		height: var(--size-icon-tile);
		flex-shrink: 0;
		display: grid;
		place-items: center;
		border-radius: var(--radius-10);
		background: var(--soft);
		color: var(--fg);
	}
	.tile.google {
		background: var(--google-tile);
	}
	.tile.folder {
		color: var(--folder);
	}
	b {
		display: block;
		font-size: var(--text-title-3);
		line-height: var(--lh-title-3);
		font-weight: var(--weight-semibold);
	}
	small {
		display: block;
		font-size: var(--text-callout);
		line-height: var(--lh-callout);
		color: var(--muted);
	}
</style>
