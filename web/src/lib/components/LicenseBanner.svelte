<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- LC4, LC4b, LC7: over Phones, in the strip under the titlebar, a trial's
     days left, or a plan or trial ended, with the way to buy. LC1f: over
     Phones and Settings, the day the beta ends. -->
<script lang="ts">
	import Icon from './Icon.svelte';
	import Strip from './Strip.svelte';
	import PlanDialog from './PlanDialog.svelte';
	import type { Place } from '#lib/library.js';
	import { dayOf as on, daysLeft } from '#lib/license.js';
	import { plan, lookLicense } from '#lib/license.svelte.js';
	import { text } from '#lib/strings.js';

	let { place }: { place: Place } = $props();
	let buying = $state(false);
	const onSale = $derived(plan.prices.length > 0);

	const l = $derived(place.kind === 'phones' ? plan.license : null);
	const beta = $derived(place.kind === 'phones' || place.kind === 'settings' ? plan.license : null);
	const days = $derived(l?.plan === 'trial' && l.state !== 'expired' && l.expires ? daysLeft(l.expires) : 0);
	const ended = $derived(l?.state === 'expired' && l.plan !== 'none' ? (l.expires ?? 0) : 0);
</script>

{#if beta?.plan === 'beta' && beta.expires}
	<Strip tone="neutral" title={text.betaStrip(on(beta.expires))} detail={text.betaStripDesc}>
		{#snippet icon()}<Icon name="hourglass-split" size={18} />{/snippet}
	</Strip>
{:else if days}
	<Strip tone={days <= 2 ? 'warn' : 'neutral'} title={text.trialStrip(days)} detail={text.trialStripDesc} action={onSale ? text.buy : undefined} onaction={() => (buying = true)}>
		{#snippet icon()}<Icon name="hourglass-split" size={18} />{/snippet}
	</Strip>
{:else if ended && l}
	<Strip
		tone="err"
		title={l.plan === 'trial' ? text.trialEnded(on(ended)) : text.planEnded(text.planNames[l.plan], on(ended))}
		detail={!onSale ? text.endedDesc : l.plan === 'trial' ? text.trialEndedDesc : text.planEndedDesc}
		action={!onSale ? undefined : l.plan === 'trial' ? text.buy : text.renew}
		onaction={() => (buying = true)}
	>
		{#snippet icon()}<Icon name="calendar-x" size={18} />{/snippet}
	</Strip>
{/if}
{#if buying}<PlanDialog onclose={() => ((buying = false), lookLicense())} />{/if}
