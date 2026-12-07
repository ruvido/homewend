<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- LC1b–LC1c, LC2: Buy in one dialog — the plan chosen, paid in the browser,
     waited for, then its Recovery Kit; or the kit alone, from Settings. -->
<script lang="ts">
	import Dialog from './Dialog.svelte';
	import Icon from './Icon.svelte';
	import Qr from './Qr.svelte';
	import Choices from './Choices.svelte';
	import PrimaryButton from './PrimaryButton.svelte';
	import SecondaryButton from './SecondaryButton.svelte';
	import { checkout, getKit, getLicense, getPlans, type Plan, type Price } from '#lib/api.js';
	import { kitLink, priceOf, yearlySaves } from '#lib/license.js';
	import { plan } from '#lib/license.svelte.js';
	import { reveal } from '#lib/motion.js';
	import { text } from '#lib/strings.js';

	let { kit = false, onclose }: { /** The kit alone, nothing bought. */ kit?: boolean; onclose: () => void } = $props();

	// Where it starts only: the dialog then goes its own way.
	// svelte-ignore state_referenced_locally
	let step = $state<'choose' | 'wait' | 'kit'>(kit ? 'kit' : 'choose');
	let chosen = $state<Plan>('lifetime');
	let url = '';
	let failed = $state('');
	let words = $state<string[]>([]);
	let saved = $state(false);
	// With no answer, the plans without prices: the seller's page shows them.
	let prices = $state<Price[]>([]);
	// svelte-ignore state_referenced_locally
	if (!kit) getPlans().then((p) => (prices = p.plans), () => {});
	const items = $derived.by(() => {
		const saves = yearlySaves(prices);
		return text.plans.map((p) => {
			const price = prices.find((q) => q.plan === p.plan);
			return {
				key: p.plan,
				label: p.label,
				detail: p.plan === 'yearly' && saves ? text.saves(p.detail, saves) : p.detail,
				aside: price ? priceOf(price) : '',
				note: p.per
			};
		});
	});

	async function buy() {
		failed = '';
		try {
			({ url } = await checkout(chosen));
			window.open(url, '_blank');
			step = 'wait';
		} catch {
			failed = text.planUnreached;
		}
	}

	// LC1c: the plan chosen shows once the seller has told the server; asked
	// two seconds after each answer while the dialog waits.
	$effect(() => {
		if (step !== 'wait') return;
		let t: ReturnType<typeof setTimeout>;
		let gone = false;
		const ask = () =>
			(t = setTimeout(async () => {
				const l = await getLicense().catch(() => null);
				if (gone) return;
				if (l?.plan === chosen && (l.state === 'active' || l.state === 'grace')) {
					plan.license = l;
					step = 'kit';
				} else ask();
			}, 2000));
		ask();
		return () => {
			gone = true;
			clearTimeout(t);
		};
	});

	$effect(() => {
		if (step === 'kit' && !words.length) getKit().then((k) => (words = k.words), () => (failed = text.planUnreached));
	});

	// The PDF is the sheet below, as print draws it; in a browser, its own
	// print dialog saves it.
	async function save() {
		if (window.shell) saved = (await window.shell.savePdf(text.kitFile)) || saved;
		else (window.print(), (saved = true));
	}
</script>

{#snippet chooseActions()}
	<SecondaryButton onclick={onclose}>{text.cancel}</SecondaryButton>
	<PrimaryButton onclick={buy}>{text.continue}</PrimaryButton>
{/snippet}
{#snippet waitActions()}
	<SecondaryButton onclick={onclose}>{text.close}</SecondaryButton>
	<SecondaryButton onclick={() => window.open(url, '_blank')}>{text.openPageAgain}</SecondaryButton>
{/snippet}
{#snippet kitActions()}
	<SecondaryButton disabled={!saved} onclick={onclose}>{text.savedIt}</SecondaryButton>
	<PrimaryButton disabled={!words.length} onclick={save}><Icon name="download" size={16} />{text.saveAsPdf}</PrimaryButton>
{/snippet}

<Dialog
	title={step === 'choose' ? text.choosePlan : step === 'wait' ? text.finishInBrowser : text.saveKitTitle}
	wide={step === 'kit'}
	actions={step === 'choose' ? chooseActions : step === 'wait' ? waitActions : kitActions}
	oncancel={onclose}
>
	{#if step === 'choose'}
		<div in:reveal out:reveal={{ leaving: true }}>
			<Choices
				label={text.choosePlan}
				{items}
				{chosen}
				onpick={(k) => (chosen = k as Plan)}
			/>
		</div>
	{:else if step === 'wait'}
		<span class="wait" in:reveal out:reveal={{ leaving: true }}><span class="spin"><Icon name="arrow-repeat" size={16} /></span>{text.waitingPayment}</span>
	{:else}
		<p>{text.saveKitLead}</p>
		<div class="kit" in:reveal>
			<ol class="words">
				{#each words as w, i (i)}<li><span>{i + 1}</span>{w}</li>{/each}
			</ol>
			<span class="qr">{#if words.length}<Qr value={words.join(' ')} />{/if}</span>
		</div>
		<!-- What the PDF is: drawn only by print. Its link carries the words
		     for Restore to read back from the file. -->
		<div class="sheet">
			<h1>{text.kitSheet}</h1>
			<ol class="words">
				{#each words as w, i (i)}<li><span>{i + 1}</span>{w}</li>{/each}
			</ol>
			<a class="qr" href={kitLink(words)}>{#if words.length}<Qr value={words.join(' ')} />{/if}</a>
		</div>
	{/if}
	{#if failed}<p class="failed">{failed}</p>{/if}
</Dialog>

<style>
	p {
		color: var(--muted);
	}
	.failed {
		color: var(--err);
	}
	.wait {
		display: flex;
		align-items: center;
		gap: var(--space-8);
		color: var(--muted);
	}
	.spin {
		display: grid;
		animation: spin var(--motion-spin) linear infinite;
	}
	@keyframes spin {
		to {
			transform: rotate(360deg);
		}
	}
	.kit {
		display: flex;
		align-items: center;
		gap: var(--space-24);
	}
	.words {
		flex: 1;
		display: grid;
		grid-template-columns: repeat(3, 1fr);
		gap: var(--space-8) var(--space-16);
		padding: 0;
		list-style: none;
		font-family: var(--font-mono);
		color: var(--fg);
		user-select: text;
	}
	.words span {
		display: inline-block;
		width: var(--space-24);
		color: var(--faint);
	}
	.qr {
		width: var(--size-qr);
		height: var(--size-qr);
		flex-shrink: 0;
		color: var(--fg);
	}
	.sheet {
		display: none;
	}
	/* Printed, the sheet alone (on paper the theme is the light one). */
	@media print {
		:global(body *) {
			visibility: hidden;
		}
		.sheet,
		.sheet :global(*) {
			visibility: visible;
		}
		.sheet {
			display: flex;
			flex-direction: column;
			align-items: flex-start;
			gap: var(--space-24);
			position: fixed;
			inset: 0;
			padding: var(--space-40);
			background: var(--bg);
		}
		.sheet .words {
			flex: none;
			align-self: stretch;
		}
		.sheet .qr {
			width: calc(2 * var(--size-qr));
			height: calc(2 * var(--size-qr));
		}
		.sheet h1 {
			font-size: var(--text-title-1);
		}
	}
</style>
