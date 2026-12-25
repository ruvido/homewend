<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- CV1, CV2: the editor's curves, as Photomator draws them: whose curve, all
     the channels' or one's, over the photo's histogram. A click on the curve
     adds a point, a drag moves it between its neighbours, a double click or
     Delete takes it off; the ends move too, and stay. -->
<script lang="ts">
	import { tick } from 'svelte';
	import Segmented from './Segmented.svelte';
	import { reveal, swap, px } from '#lib/motion.js';
	import { channels, curveTable, mostPoints, straight, type Channel, type Curves, type Points } from '#lib/develop.js';
	import { text } from '#lib/strings.js';

	let {
		curves,
		histograms,
		disabled = false,
		oninput,
		onchange
	}: {
		curves: Curves | undefined;
		/** How many of the photo's px are of each value, by curve; none until read. */
		histograms?: Record<Channel, number[]>;
		disabled?: boolean;
		oninput: (curves: Curves) => void;
		/** The move let go. */
		onchange: () => void;
	} = $props();

	let channel = $state<Channel>('all');
	const points = $derived(curves?.[channel] ?? straight);
	const table = $derived(curveTable(points));
	const line = $derived('M' + Array.from(table, (y, x) => `${x} ${(255 - y).toFixed(1)}`).join('L'));

	// 64 steps, so a comb of single values reads as one shape; the two ends,
	// what is burnt or black, do not flatten the rest.
	const hill = $derived.by(() => {
		const h = histograms?.[channel];
		if (!h) return 'M0 255' + 'L255 255'.repeat(66) + 'Z';
		const bins = Array.from({ length: 64 }, (_, i) => h[4 * i] + h[4 * i + 1] + h[4 * i + 2] + h[4 * i + 3]);
		const top = Math.max(...bins.slice(1, -1), 1);
		return 'M0 255' + bins.map((n, i) => `L${((i * 255) / 63).toFixed(1)} ${(255 * (1 - Math.min(n / top, 1))).toFixed(1)}`).join('') + 'L255 255L255 255L255 255Z';
	});

	let selected = $state<number | null>(null);
	const at = $derived(selected === null ? undefined : points[selected]);
	// Another channel, Undo, Reset or a preset: other points than it was one of.
	let mine: Points | undefined;
	$effect(() => {
		if (points !== mine) selected = null;
	});

	let box = $state<HTMLDivElement>();
	const dot = (i: number) => box?.querySelectorAll<HTMLElement>('[role="slider"]')[i];
	const put = (to: Points) => oninput({ ...curves, [channel]: (mine = to) });

	/** The point i at x, y: never past its neighbours, never outside. */
	function move(i: number, x: number, y: number) {
		const lo = i ? points[i - 1][0] + 1 : 0, hi = i < points.length - 1 ? points[i + 1][0] - 1 : 255;
		const to: [number, number] = [Math.max(lo, Math.min(hi, Math.round(x))), Math.max(0, Math.min(255, Math.round(y)))];
		if (to[0] === points[i][0] && to[1] === points[i][1]) return false;
		put(points.with(i, to));
		return true;
	}
	/** A point on the curve at x, selected; none where there is no room. */
	function add(x: number): boolean {
		const i = points.findIndex((p) => p[0] > x);
		if (points.length >= mostPoints || i < 1 || points[i - 1][0] === x) return false;
		put(points.toSpliced(i, 0, [x, Math.max(0, Math.min(255, Math.round(table[x])))]));
		selected = i;
		return true;
	}
	/** Takes a point off, never an end. */
	function remove(i: number) {
		if (!i || i === points.length - 1) return;
		put(points.toSpliced(i, 1));
		selected = null;
		onchange();
	}

	// A press takes the point under it, or adds one where it meets the curve;
	// anywhere else it lets the selected one go.
	let drag = $state.raw<{ dx: number; dy: number } | null>(null);
	/** The press before added its point: a double click there is not one on a point. */
	let added = false;
	const where = (e: MouseEvent) => {
		const r = box!.getBoundingClientRect();
		return { x: ((e.clientX - r.left) / r.width) * 255, y: (1 - (e.clientY - r.top) / r.height) * 255, reach: (px('space-12') / r.width) * 255 };
	};
	function nearest(x: number, y: number, reach: number) {
		const far = points.map((p) => Math.hypot(p[0] - x, p[1] - y));
		const i = far.indexOf(Math.min(...far));
		return far[i] <= reach ? i : -1;
	}
	async function down(e: PointerEvent) {
		if (disabled || e.button !== 0) return;
		e.preventDefault();
		const { x, y, reach } = where(e);
		const i = nearest(x, y, reach);
		if (i >= 0) {
			selected = i;
			added = added && e.detail > 1;
		} else {
			// Where the curve is nearest, not only above or below: it may be steep.
			let near = 0, best = Infinity;
			table.forEach((v, k) => {
				const d = Math.hypot(k - x, v - y);
				if (d < best) [near, best] = [k, d];
			});
			if (best > reach || !add(near)) {
				selected = null;
				return;
			}
			added = true;
		}
		box!.setPointerCapture(e.pointerId);
		await tick();
		const p = points[selected!];
		drag = { dx: p[0] - x, dy: p[1] - y };
		dot(selected!)?.focus({ focusVisible: false } as FocusOptions);
	}
	function pull(e: PointerEvent) {
		if (!drag || selected === null) return;
		const { x, y } = where(e);
		move(selected, x + drag.dx, y + drag.dy);
	}
	function letGo() {
		if (!drag) return;
		drag = null;
		onchange();
	}
	function twice(e: MouseEvent) {
		if (disabled || added) return;
		const { x, y, reach } = where(e);
		const i = nearest(x, y, reach);
		if (i >= 0) remove(i);
	}

	// ← → ↑ ↓ move a point by one, with Shift by ten, each press a move of its
	// own, as a slider's; Enter adds one half way to the next.
	function key(e: KeyboardEvent, i: number) {
		if (disabled || e.metaKey || e.ctrlKey || e.altKey) return;
		const by = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, 1], ArrowDown: [0, -1] }[e.key];
		if (by) {
			const n = e.shiftKey ? 10 : 1;
			if (move(i, points[i][0] + n * by[0], points[i][1] + n * by[1])) onchange();
		} else if (e.key === 'Delete' || e.key === 'Backspace') {
			remove(i);
			// The point after it takes its place, and the keys.
			selected = i;
		} else if (e.key === 'Enter') {
			const k = Math.min(i, points.length - 2);
			if (add(Math.round((points[k][0] + points[k + 1][0]) / 2))) {
				onchange();
				tick().then(() => dot(k + 1)?.focus());
			}
		} else return;
		e.preventDefault();
	}
</script>

<div class="curves" class:off={disabled} class:dragging={drag}>
	<Segmented fill label={text.curveOf} options={channels.map((c) => ({ value: c, label: text.channels[c] }))} bind:selected={channel} />
	<div
		class="box {channel}"
		bind:this={box}
		role="group"
		aria-label={text.curveIn(text.channels[channel])}
		onpointerdown={down}
		onpointermove={pull}
		onpointerup={letGo}
		onpointercancel={letGo}
		ondblclick={twice}
	>
		<svg viewBox="0 0 255 255" preserveAspectRatio="none" aria-hidden="true">
			<path class="hill" d={hill} />
			<path class="grid" d="M63.75 0V255M127.5 0V255M191.25 0V255M0 63.75H255M0 127.5H255M0 191.25H255" />
			<path class="zero" d="M0 255L255 0" />
			<path class="line" d={line} />
		</svg>
		{#each points as [x, y], i (i)}
			<i
				class:on={i === selected}
				style:left="{(x / 255) * 100}%"
				style:top="{(1 - y / 255) * 100}%"
				role="slider"
				tabindex={disabled ? -1 : 0}
				aria-label={text.pointOf(i + 1, points.length)}
				aria-valuemin="0"
				aria-valuemax="255"
				aria-valuenow={y}
				aria-valuetext="{text.lightIn(x)}, {text.lightOut(y)}"
				aria-disabled={disabled}
				onfocus={() => (selected = i)}
				onkeydown={(e) => key(e, i)}
				in:swap
				out:swap={{ leaving: true }}
			></i>
		{/each}
	</div>
	{#if at}
		<div class="say" in:reveal out:reveal={{ leaving: true }}><span>{text.lightIn(at[0])}</span><span>{text.lightOut(at[1])}</span></div>
	{/if}
</div>

<style>
	.curves {
		display: flex;
		flex-direction: column;
		gap: var(--space-12);
	}
	.box {
		--curve: var(--fg);
		position: relative;
		aspect-ratio: 1;
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-8);
		background: var(--bg);
		touch-action: none;
	}
	.red {
		--curve: var(--err);
	}
	.green {
		--curve: var(--ok);
	}
	.blue {
		--curve: var(--accent);
	}
	.off {
		--curve: var(--faint);
	}
	svg {
		display: block;
		width: 100%;
		height: 100%;
		overflow: visible;
	}
	path {
		fill: none;
		vector-effect: non-scaling-stroke;
	}
	.hill {
		fill: var(--line);
		transition: d var(--motion-base) var(--ease-out);
	}
	.grid {
		stroke: var(--border);
		stroke-width: var(--size-hairline);
	}
	.zero {
		stroke: var(--faint);
		stroke-width: var(--size-hairline);
	}
	/* Reset, Undo, a preset and another channel move the line to its new
	   place; a drag, with no delay. */
	.line {
		stroke: var(--curve);
		stroke-width: var(--size-stroke);
		transition:
			d var(--motion-base) var(--ease-out),
			stroke var(--motion-base) var(--ease-out);
	}
	i {
		position: absolute;
		width: var(--space-8);
		height: var(--space-8);
		translate: -50% -50%;
		border-radius: var(--radius-full);
		background: var(--curve);
		box-shadow: 0 0 0 var(--space-2) var(--bg);
		transition:
			left var(--motion-base) var(--ease-out),
			top var(--motion-base) var(--ease-out),
			background var(--motion-base) var(--ease-out),
			box-shadow var(--motion-fast) var(--ease-out);
	}
	i.on {
		box-shadow: 0 0 0 var(--space-2) var(--fg);
	}
	i:focus-visible {
		outline: var(--size-focus) solid var(--accent);
		outline-offset: var(--space-4);
	}
	.dragging .line {
		transition: none;
	}
	.dragging i {
		transition: box-shadow var(--motion-fast) var(--ease-out);
	}
	.say {
		display: flex;
		justify-content: space-between;
		color: var(--muted);
		font-size: var(--text-callout);
		line-height: var(--lh-callout);
		font-variant-numeric: tabular-nums;
	}
	@media (prefers-reduced-motion: reduce) {
		.hill,
		.line,
		i {
			transition: none;
		}
	}
</style>
