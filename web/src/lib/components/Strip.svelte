<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- D1's strip under the titlebar: an icon, what happened, and at most one
     action; its tone says how much it matters. -->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { reveal } from '#lib/motion.js';

	let {
		tone = 'accent',
		icon,
		title,
		detail,
		action,
		onaction
	}: {
		tone?: 'accent' | 'neutral' | 'ok' | 'warn' | 'err';
		icon: Snippet;
		title: string;
		detail: string;
		action?: string;
		onaction?: () => void;
	} = $props();
</script>

<div class="banner {tone}" in:reveal out:reveal={{ leaving: true }}>
	<span class="icon">{@render icon()}</span>
	<div class="text"><b>{title}</b><span>{detail}</span></div>
	{#if action}<button class="act" onclick={onaction}>{action}</button>{/if}
</div>

<style>
	.banner {
		transition: background-color var(--motion-base) var(--ease-out);
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 12px 24px;
		border-bottom: 1px solid var(--line);
		background: var(--accent-soft);
		font-size: var(--text-body);
	}
	/* A state, nothing wrong: a trial's days. */
	.neutral {
		background: var(--soft);
	}
	.err {
		background: var(--err-soft);
	}
	.warn {
		background: var(--warn-soft);
	}
	.ok {
		background: var(--ok-soft);
	}
	.icon {
		display: grid;
		color: var(--accent);
		transition: color var(--motion-base) var(--ease-out);
	}
	.neutral .icon {
		color: var(--muted);
	}
	.err .icon {
		color: var(--err);
	}
	.warn .icon {
		color: var(--warn);
	}
	.ok .icon {
		color: var(--ok);
	}
	.text {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
	b {
		color: var(--fg);
		font-weight: 600;
	}
	.text span {
		font-size: var(--text-callout);
		color: var(--muted);
	}
	/* The design system's primary button, at the control's size. */
	.act {
		height: var(--size-control);
		padding: 0 var(--control-pad-x);
		border-radius: var(--radius-control);
		background: var(--action);
		color: var(--on-action);
		font-size: var(--text-control);
		font-weight: var(--weight-medium);
		white-space: nowrap;
	}
</style>
