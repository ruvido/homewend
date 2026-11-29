<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- One setting of the editor, as Photomator and Photos draw theirs: the name,
     the value at the right, a thin track and a round knob. Bipolar, a notch
     marks zero and the fill runs from it; a colour one draws its scale. -->
<script lang="ts">
	import Icon from './Icon.svelte';
	import { text } from '#lib/strings.js';

	let {
		label,
		value,
		min = -100,
		max = 100,
		shown,
		track,
		disabled = false,
		oninput,
		onchange,
		onreset
	}: {
		label: string;
		value: number;
		min?: number;
		max?: number;
		/** The value as written, when not the number itself: "+3.5°", "70%". */
		shown?: string;
		/** A colour slider: the track is its scale, with no fill. */
		track?: 'warmth' | 'vivid';
		disabled?: boolean;
		oninput: (v: number) => void;
		/** The move let go. */
		onchange?: () => void;
		/** Back to zero: its button, or a double click. */
		onreset?: () => void;
	} = $props();

	const pc = (v: number) => ((v - min) / (max - min)) * 100;
	const zero = $derived(pc(Math.max(min, 0)));
	const at = $derived(pc(value));
	// Reset glides the knob back; a drag moves it with no delay.
	let gliding = $state(false);
	function reset() {
		gliding = true;
		onreset?.();
	}
	// ← → move it by one, as a native one; with Shift by ten, each press a move of its own.
	function key(e: KeyboardEvent) {
		const by = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1 }[e.key];
		if (!by || !e.shiftKey) return;
		e.preventDefault();
		const to = Math.max(min, Math.min(max, value + 10 * by));
		if (to === value) return;
		oninput(to);
		onchange?.();
	}
</script>

<div class="slider" class:set={value !== 0} class:bipolar={min < 0} class:off={disabled} class:gliding class:warmth={track === 'warmth'} class:vivid={track === 'vivid'}>
	<span>{label}</span>
	{#if value !== 0 && !disabled && onreset}
		<button class="reset" aria-label={`${text.reset} ${label}`} title={text.reset} onclick={reset}><Icon name="arrow-counterclockwise" size={12} /></button>
	{/if}
	<b>{shown ?? (value > 0 && min < 0 ? `+${value}` : value < 0 ? `−${-value}` : `${value}`)}</b>
	<div class="track" style:--from="{Math.min(at, zero)}%" style:--to="{Math.max(at, zero)}%" style:--at="{at}%">
		<i ontransitionend={(e) => e.propertyName === 'left' && (gliding = false)}></i>
		<input
			type="range"
			{min}
			{max}
			step="1"
			{value}
			{disabled}
			aria-label={label}
			aria-valuetext={shown}
			oninput={(e) => ((gliding = false), oninput(+e.currentTarget.value))}
			{onchange}
			onkeydown={key}
			ondblclick={reset}
		/>
	</div>
</div>

<style>
	.slider {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto auto;
		align-items: center;
		column-gap: var(--space-4);
		row-gap: var(--space-6);
		color: var(--text);
		font-size: var(--text-body);
		line-height: var(--lh-body);
	}
	b {
		grid-column: 3;
		min-width: var(--space-32);
		color: var(--muted);
		font-family: var(--font-mono);
		font-size: var(--text-callout);
		font-weight: var(--weight-regular);
		font-variant-numeric: tabular-nums;
		text-align: right;
	}
	.set,
	.set b {
		color: var(--fg);
	}
	.reset {
		grid-column: 2;
		width: var(--size-control-sm);
		height: var(--size-control-sm);
		display: grid;
		place-items: center;
		/* Over the line, not making it taller: a set slider's row is the others'. */
		margin: calc((var(--lh-body) - var(--size-control-sm)) / 2) 0;
		border-radius: var(--radius-6);
		color: var(--muted);
		visibility: hidden;
	}
	.slider:hover .reset {
		visibility: visible;
	}
	.reset:hover {
		background: var(--state-hover);
		color: var(--fg);
	}
	.track {
		grid-column: 1 / -1;
		position: relative;
		height: var(--size-slider-track);
		margin: var(--space-6) 0;
		border-radius: var(--radius-full);
		background: var(--field);
	}
	.track::before {
		content: '';
		position: absolute;
		top: 0;
		bottom: 0;
		left: var(--from);
		right: calc(100% - var(--to));
		border-radius: inherit;
		background: var(--fg);
	}
	.bipolar .track::after {
		content: '';
		position: absolute;
		left: 50%;
		top: calc(-1 * var(--space-4));
		bottom: calc(-1 * var(--space-4));
		width: var(--size-hairline);
		background: var(--muted);
	}
	.warmth .track {
		background: linear-gradient(90deg, var(--track-cool), var(--field) 50%, var(--track-warm));
	}
	.vivid .track {
		background: linear-gradient(90deg, var(--field), var(--track-vivid));
	}
	.warmth .track::before,
	.vivid .track::before {
		display: none;
	}
	i {
		position: absolute;
		z-index: 1;
		top: 50%;
		left: var(--at);
		width: var(--size-slider-thumb);
		height: var(--size-slider-thumb);
		translate: -50% -50%;
		border-radius: var(--radius-full);
		background: var(--fg);
		box-shadow: var(--shadow-button);
		pointer-events: none;
		transition: box-shadow var(--motion-fast) var(--ease-out);
	}
	.gliding i {
		transition:
			left var(--motion-base) var(--ease-out),
			box-shadow var(--motion-fast) var(--ease-out);
	}
	.gliding .track::before {
		transition:
			left var(--motion-base) var(--ease-out),
			right var(--motion-base) var(--ease-out);
	}
	.slider:not(.off):hover i {
		box-shadow: 0 0 0 var(--space-6) var(--state-hover);
	}
	.slider:not(.off):has(input:active) i {
		box-shadow: 0 0 0 var(--space-6) var(--state-pressed);
	}
	.slider:has(input:focus-visible) i {
		outline: var(--size-focus) solid var(--accent);
		outline-offset: var(--space-2);
	}
	/* The native range, unseen over the track: the pointer and the keys. Its
	   knob as wide as the drawn one, so the two stay under the pointer. */
	input {
		position: absolute;
		inset: calc(-1 * var(--space-8)) calc(-1 * var(--size-slider-thumb) / 2);
		width: calc(100% + var(--size-slider-thumb));
		margin: 0;
		opacity: 0;
		appearance: none;
	}
	input::-webkit-slider-thumb {
		appearance: none;
		width: var(--size-slider-thumb);
		height: var(--size-slider-thumb);
	}
	.off,
	.off b {
		color: var(--faint);
	}
	.off .track::before,
	.off i {
		background: var(--faint);
		box-shadow: none;
	}
	@media (prefers-reduced-motion: reduce) {
		i,
		.gliding i,
		.gliding .track::before {
			transition: none;
		}
	}
</style>
