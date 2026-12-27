<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The window opens on the library; before it has a folder, it asks for one. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import FirstFolder from '#lib/screens/FirstFolder.svelte';
	import Opening from '#lib/components/Opening.svelte';
	import { getLibrary } from '#lib/api.js';

	let asking = $state(false);
	onMount(async () => {
		if ((await getLibrary()).dir) goto('/library', { replaceState: true });
		else asking = true;
	});
</script>

{#if asking}<FirstFolder />{:else}<Opening />{/if}
