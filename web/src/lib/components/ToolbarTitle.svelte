<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- The window's title as a toolbar item: the photo's date over its file. -->
<script lang="ts">
	let { title, detail }: { title: string; detail?: string } = $props();
</script>

<div>
	<b>{title}</b>
	{#if detail}<span>{detail}</span>{/if}
</div>

<style>
	div {
		min-width: 0;
		display: flex;
		flex-direction: column;
		margin: 0 var(--space-8);
	}
	b,
	span {
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	b {
		font-size: var(--text-body);
		line-height: var(--lh-body);
		font-weight: var(--weight-semibold);
	}
	span {
		color: var(--muted);
		font-size: var(--text-subheadline);
		line-height: var(--lh-subheadline);
	}
</style>
