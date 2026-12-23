<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The app's name, in the title bar of every window. -->
<script lang="ts">
	import Mark from './Mark.svelte';
	import Pill from './Pill.svelte';
	import { text } from '#lib/strings.js';
</script>

<span class="brand"><Mark />{text.brand}<!-- Said until the first release that is not a beta. --><Pill tone="accent">{text.betaMark}</Pill></span>

<style>
	.brand {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		font-size: var(--text-title-3);
		font-weight: 700;
		color: var(--fg);
	}
</style>
