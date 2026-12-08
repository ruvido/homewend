<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The albums' one menu (AL2, AL2b, AL3, AL4f): from the selection's or
     the viewer's button, under it, or from a right-click, at the pointer. -->
<script lang="ts">
	import Menu from './Menu.svelte';
	import { albumItems, albums, searched } from '#lib/albums.svelte.js';
	import { text } from '#lib/strings.js';
</script>

{#if albums.picking}
	{@const p = albums.picking}
	{@const many = searched(p)}
	<Menu
		items={many ? [] : albumItems(p)}
		find={many ? { placeholder: text.findAlbum, items: (q) => albumItems(p, q) } : undefined}
		anchor={p.anchor}
		at={p.at}
		pulldown={!p.at}
		grow
		onclose={() => (albums.picking = null)}
	/>
{/if}
