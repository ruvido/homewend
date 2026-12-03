<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- I0: Import asks where the photos are, as a sign-in asks with whom: a card
     put in first, then a folder, Google, an Aperture library. -->
<script lang="ts">
	import { goto } from '$app/navigation';
	import Dialog from './Dialog.svelte';
	import Icon from './Icon.svelte';
	import SecondaryButton from './SecondaryButton.svelte';
	import { app, cards } from '#lib/app.svelte.js';
	import { text } from '#lib/strings.js';

	let { onclose }: { onclose: () => void } = $props();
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
	<p class="where">{text.importWhere}</p>
	<div class="sources">
		{#each cards.list as c (c.path)}
			<button onclick={() => to(`/import?card=${encodeURIComponent(c.path)}`)}
				><span class="tile"><Icon name="sd-card" size={20} /></span><span><b>{c.name}</b><small>{text.sourceCard}</small></span></button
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
					><g transform="translate(1 1) scale(0.375)"
						><path
							fill="#EA4335"
							d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"
						/><path
							fill="#4285F4"
							d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"
						/><path
							fill="#FBBC05"
							d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"
						/><path
							fill="#34A853"
							d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"
						/></g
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
	.where {
		margin: 0;
		color: var(--muted);
	}
	.sources {
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
	}
	button {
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
