<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- LC3, LC3b: a plan brought back with its Recovery Kit, its 12 words typed
     or its PDF opened; a word of no kit marked where it was typed. -->
<script lang="ts">
	import Dialog from './Dialog.svelte';
	import Icon from './Icon.svelte';
	import PrimaryButton from './PrimaryButton.svelte';
	import SecondaryButton from './SecondaryButton.svelte';
	import { ApiError, checkWords, restoreKit } from '#lib/api.js';
	import { kitWords } from '#lib/license.js';
	import { lookLicense } from '#lib/license.svelte.js';
	import { reveal } from '#lib/motion.js';
	import { text } from '#lib/strings.js';
	import { settled } from '#lib/settled.js';

	let { onclose }: { onclose: () => void } = $props();

	let words = $state<string[]>(Array(12).fill(''));
	// The fields left after typing: a word half typed is not marked yet.
	let left = $state<boolean[]>(Array(12).fill(false));
	let checked = $state<{ bad: number[]; kit: boolean }>({ bad: [], kit: false });
	let failed = $state('');
	let busy = $state(false);
	const fields: HTMLInputElement[] = [];
	let file: HTMLInputElement;

	const check = settled((typed: string[]) => checkWords(typed).then((c) => typed.every((w, i) => w === words[i].trim()) && (checked = c), () => {}));
	$effect(() => check(words.map((w) => w.trim())));
	const bad = $derived(checked.bad.filter((i) => left[i]));
	const line = $derived(
		failed || (bad.length ? text.notAWord(bad[0] + 1) : words.every((w) => w.trim()) && !checked.bad.length && !checked.kit ? text.notAKit : '')
	);

	// A space or Enter goes to the next word; words pasted together fill the
	// fields from this one on.
	function key(e: KeyboardEvent, i: number) {
		if ((e.key === ' ' || e.key === 'Enter') && i < 11) {
			e.preventDefault();
			fields[i + 1].focus();
		}
	}
	function paste(e: ClipboardEvent, i: number) {
		const said = (e.clipboardData?.getData('text') ?? '').trim().toLowerCase().split(/\s+/);
		if (said.length < 2) return;
		e.preventDefault();
		fill(said, i);
	}
	function fill(said: string[], from = 0) {
		said.slice(0, 12 - from).forEach((w, j) => ((words[from + j] = w), (left[from + j] = true)));
		failed = '';
	}

	async function open() {
		const f = file.files?.[0];
		file.value = '';
		if (!f) return;
		const said = kitWords(await f.arrayBuffer());
		if (said) fill(said);
		else failed = text.notAKitPdf;
	}

	async function restore() {
		busy = true;
		failed = '';
		try {
			await restoreKit(words.map((w) => w.trim()));
			await lookLicense();
			onclose();
		} catch (e) {
			failed = e instanceof ApiError && e.status === 409 ? text.planHere : e instanceof ApiError && e.status === 400 ? text.notAKit : text.planUnreached;
		} finally {
			busy = false;
		}
	}
</script>

{#snippet actions()}
	<SecondaryButton onclick={onclose}>{text.cancel}</SecondaryButton>
	<PrimaryButton disabled={!checked.kit || busy} onclick={restore}>{text.restore}</PrimaryButton>
{/snippet}

<Dialog title={text.restorePlan} {actions} oncancel={onclose}>
	<p>{text.restoreLead}</p>
	<div class="fields">
		{#each words as _, i (i)}
			<label class="field" class:err={bad.includes(i)}>
				<span>{i + 1}</span>
				<input
					bind:this={fields[i]}
					bind:value={words[i]}
					aria-label={text.wordNumber(i + 1)}
					aria-invalid={bad.includes(i)}
					spellcheck="false"
					autocomplete="off"
					autocapitalize="off"
					onkeydown={(e) => key(e, i)}
					onpaste={(e) => paste(e, i)}
					onblur={() => words[i].trim() && (left[i] = true)}
					oninput={() => ((left[i] = false), (failed = ''))}
				/>
			</label>
		{/each}
	</div>
	{#if line}<p class="err-line" in:reveal out:reveal={{ leaving: true }}>{line}</p>{/if}
	<div class="or">{text.or}</div>
	<span class="pdf"><SecondaryButton onclick={() => file.click()}><Icon name="file-earmark-pdf" size={16} />{text.openKitPdf}</SecondaryButton></span>
	<input bind:this={file} type="file" accept="application/pdf,.pdf" hidden onchange={open} />
</Dialog>

<style>
	p {
		color: var(--muted);
	}
	.err-line {
		color: var(--err);
	}
	.fields {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: var(--space-8);
	}
	/* The design system's Field, its number before the word. */
	.field {
		height: var(--size-control);
		display: flex;
		align-items: center;
		gap: var(--space-6);
		padding: 0 var(--control-pad-x);
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-control);
		background: var(--surface);
		font-family: var(--font-mono);
		font-size: var(--text-control);
		line-height: var(--lh-control);
		transition:
			border-color var(--motion-fast) var(--ease-out),
			box-shadow var(--motion-fast) var(--ease-out);
	}
	.field:focus-within {
		border-color: var(--accent);
		box-shadow: 0 0 0 var(--size-hairline) var(--accent);
	}
	.field.err {
		border-color: var(--err);
		box-shadow: 0 0 0 var(--size-hairline) var(--err);
	}
	.field span {
		color: var(--faint);
	}
	input {
		flex: 1;
		min-width: 0;
		padding: 0;
		border: 0;
		background: none;
		color: var(--fg);
		font: inherit;
		outline: none;
	}
	.or {
		display: flex;
		align-items: center;
		gap: var(--space-12);
		font-size: var(--text-callout);
		color: var(--faint);
	}
	.or::before,
	.or::after {
		content: '';
		flex: 1;
		height: var(--size-hairline);
		background: var(--line);
	}
	.pdf {
		align-self: flex-start;
	}
</style>
