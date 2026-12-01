<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- P1–P3, P5: the phones paired with this computer, and those no longer; Add a phone shows the code. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { flip } from 'svelte/animate';
	import { moving, reveal, swap } from '#lib/motion.js';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import PairCard from '#lib/components/PairCard.svelte';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import Whose from '#lib/components/Whose.svelte';
	import AskWhose from '#lib/components/AskWhose.svelte';
	import { ApiError, getPhones, startPairing, stopPairing, unpair, type Phone, type Unpaired } from '#lib/api.js';
	import { ago, span } from '#lib/format.js';
	import { text } from '#lib/strings.js';
	import { app } from '#lib/app.svelte.js';

	// null until the first answer: "No phone yet" never flashes before the list.
	let phones = $state<Phone[] | null>(null);
	let unpaired = $state<Unpaired[]>([]);
	let unreachable = $state(false);
	let failed = $state('');
	// The code shown, while a phone is awaited.
	let code = $state('');
	let adding = $state(false);
	let typed = $state('');
	// A name being typed for someone else: no code until it is done, or a
	// phone scanning meanwhile would file into half a name.
	let naming = $state(false);
	// Bumped to ask a new code for the same profile: the last one expired.
	let renew = $state(0);
	// P6: whose phone it is is asked every time, nobody chosen beforehand: a
	// default went unnoticed, and a phone backed up into someone else's.
	let asking = $state(false);
	const profile = $derived(typed.trim());
	function whose(p: string) {
		typed = p;
		naming = p === '';
		asking = false;
		adding = true;
	}
	let menu = $state<{ items: MenuItem[]; anchor: HTMLElement } | null>(null);

	async function look() {
		try {
			const p = await getPhones();
			if (code && !p.pairing) {
				// A phone used the code: the card gives way to its row. No new
				// phone: the code expired, and a new one takes its place.
				if (p.phones.length > (phones?.length ?? 0)) ((code = ''), (adding = false));
				else renew++;
			}
			phones = p.phones;
			unpaired = p.unpaired;
			unreachable = !!p.unreachable;
			failed = '';
		} catch (e) {
			failed = String(e);
		}
	}
	// "5 min ago" is of when the page was opened.
	const now = Date.now();
	onMount(() => {
		look();
		// Faster while a phone is awaited, so its row comes as it pairs.
		let t: ReturnType<typeof setTimeout>;
		let gone = false;
		const tick = () => (t = setTimeout(async () => (await look(), gone || tick()), code ? 1000 : 10000));
		tick();
		return () => {
			gone = true;
			clearTimeout(t);
			if (adding) stopPairing();
		};
	});

	// The code is the profile's: another chosen, another code.
	$effect(() => {
		const p = profile;
		void renew;
		if (!adding || !p || naming) return;
		startPairing(p).then(
			(r) => adding && profile === p && (code = r.qr),
			(e) => (failed = e instanceof ApiError && e.status === 422 ? text.profileCase : String(e))
		);
	});
	function cancel() {
		stopPairing();
		((code = ''), (adding = false), (naming = false), (typed = ''));
	}

	const minute = 60_000;
	type State = 'up' | 'going' | 'paused' | 'stopped' | 'away' | 'paired';
	const states: Record<State, { tone: string; status: (p: Phone) => string }> = {
		away: { tone: 'warn', status: () => text.phoneNotSeen },
		going: { tone: 'accent', status: () => text.phoneBackingUp },
		// Its last backup ended before every photo came: not backed up.
		paused: { tone: 'warn', status: (p) => text.phonePaused(leftOf(p)) },
		stopped: { tone: 'err', status: (p) => text.phoneStopped(leftOf(p)) },
		up: { tone: 'ok', status: () => text.phoneBackedUp },
		paired: { tone: 'faint', status: () => text.phonePaired }
	};
	// P1: the computer counts what a phone said it would send (app.backups).
	// Paused or stopped is said by the engine at once; its record keeps it
	// past a restart.
	const backingOf = (p: Phone) => app.backups.find((b) => b.id === p.id);
	const leftOf = (p: Phone) => {
		const b = backingOf(p);
		return b ? b.of - b.done : (p.left ?? 0);
	};
	function stateOf(p: Phone): State {
		if (p.seen && now - Date.parse(p.seen) > 7 * 24 * 60 * minute) return 'away';
		const b = backingOf(p);
		if (b) return b.state ?? 'going';
		if (p.paused) return 'paused';
		if (p.left) return 'stopped';
		return p.photos > 0 ? 'up' : 'paired';
	}
	const counts = $derived.by(() => {
		const n = { up: 0, going: 0, paused: 0, stopped: 0, away: 0, paired: 0 };
		for (const p of phones ?? []) n[stateOf(p)]++;
		return n;
	});

	function more(e: MouseEvent, p: Phone) {
		menu = {
			anchor: e.currentTarget as HTMLElement,
			items: [{ icon: 'plug', label: text.unpair, run: async () => (await unpair(p.id), look()) }]
		};
	}
</script>

<div class="listing">
	<header>
		<div>
			<h1>{text.phones}</h1>
			{#if phones}{#if phones.length}<p in:reveal out:reveal={{ leaving: true }}>{text.phonesLine(counts)}</p>{/if}{/if}
		</div>
		{#if !adding}<PrimaryButton onclick={() => (asking = true)}><Icon name="plus-lg" size={16} />{text.addPhone}</PrimaryButton>{/if}
	</header>
	{#if unreachable}<p class="err">{text.phonesUnreachable}</p>{/if}
	{#if failed}<p class="err">{failed}</p>{/if}
	{#if adding}
		<!-- P2: whose phone, then its code, coming as one block; the code's
		     place kept until the code comes. -->
		<div class="adding" in:reveal out:reveal={{ leaving: true }}>
			<Whose bind:typed bind:naming {profile} />
			<PairCard code={naming ? '' : code} oncancel={cancel} />
		</div>
	{/if}
	{#if asking}
		<AskWhose title={text.whosePhone} lead={text.whosePhoneLead} onpick={whose} onelse={() => whose('')} oncancel={() => (asking = false)} />
	{/if}

	{#if phones?.length === 0 && !unpaired.length && !adding}
		<p class="muted">{text.noPhones}</p>
	{/if}
	<!-- Inside the first answer's block: what it brings does not move in. -->
	{#if phones}
		{#if phones.length}
			<div class="paired" in:reveal out:reveal={{ leaving: true }}>
				<table>
					<thead>
						<tr><th>{text.phoneCol}</th><th>{text.accountCol}</th><th>{text.lastBackupCol}</th><th>{text.backedUpCol}</th><th>{text.statusCol}</th><th></th></tr>
					</thead>
					<tbody>
						{#each phones as p (p.id)}
							{@const s = states[stateOf(p)]}
							{@const b = backingOf(p)}
							<tr out:swap={{ leaving: true }} animate:flip={moving()}>
								<td><span class="name"><Icon name="phone" size={16} /><b>{p.name}</b></span></td>
								<td>{p.profile}</td>
								<td>{p.backup ? ago(new Date(p.backup), new Date(now)) : '—'}</td>
								<td>{b ? text.ofTotal(b.done, b.of) : p.photos.toLocaleString('en')}</td>
								<td>
									{#if b && !b.state}
										<!-- P1s: backing up is the bar alone, gliding as photos arrive. -->
										<span class="bar" role="progressbar" aria-label={s.status(p)} aria-valuemin={0} aria-valuenow={b.done} aria-valuemax={b.of}><b style:width="{(b.done / b.of) * 100}%"></b></span>
									{:else}
										<span class="status {s.tone}"><i></i><b>{s.status(p)}</b></span>
									{/if}
								</td>
								<td class="act">
									<span class="slot"
										><button class="more" aria-haspopup="menu" aria-label={text.moreActions} onclick={(e) => more(e, p)}
											><Icon name="three-dots" size={16} /></button
										></span
									>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
		{#if unpaired.length}
			<div class="unpaired" in:reveal>
				<table>
					<thead>
						<tr><th>{text.unpairedCol}</th><th>{text.accountCol}</th><th>{text.pairedCol}</th><th>{text.broughtCol}</th><th>{text.byCol}</th><th></th></tr>
					</thead>
					<tbody>
						{#each unpaired as p (p.unpaired)}
							<tr in:swap animate:flip={moving()}>
								<td><span class="name"><Icon name="phone" size={16} /><b>{p.name}</b></span></td>
								<td>{p.profile}</td>
								<td>{span(new Date(p.paired), new Date(p.unpaired))}</td>
								<td>{p.photos.toLocaleString('en')}</td>
								<td><span class="status faint"><i></i><b>{text.byWhom[p.by]}</b></span></td>
								<td class="act"><span class="slot"></span></td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	{/if}
</div>

{#if menu}<Menu items={menu.items} anchor={menu.anchor} onclose={() => (menu = null)} />{/if}

<style>
	/* One box for the block to open in: the listing's column, again inside it. */
	.adding {
		display: flex;
		flex-direction: column;
		gap: var(--space-24);
	}
	header {
		display: flex;
		align-items: center;
		gap: var(--space-24);
	}
	header p {
		color: var(--muted);
	}
	header > div {
		flex: 1;
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
	}
	.bar {
		display: block;
		width: var(--size-slot-w);
		height: var(--space-8);
		border-radius: var(--radius-full);
		background: var(--field);
		overflow: hidden;
	}
	.bar b {
		display: block;
		height: 100%;
		border-radius: var(--radius-full);
		background: var(--accent);
		transition: width var(--motion-ambient) var(--ease-out);
	}
	.err {
		color: var(--err);
	}
	/* Leaving, a row is taken out of the table to fade where it was (svelte's
	   flip): it keeps its columns as a table of its own. */
	tr:global([inert]) {
		display: table;
		table-layout: fixed;
	}
	:is(th, td):nth-child(1) {
		width: 26%;
	}
	:is(th, td):nth-child(6) {
		width: 96px;
	}
	/* Too narrow for equal columns to hold the two dates (135px with their
	   gap), or a status whole: each takes its content, the empty one nothing. */
	.paired,
	.unpaired {
		container-type: inline-size;
	}
	/* Empty, it has no baseline: a row is as tall as the paired ones. */
	.unpaired .slot {
		vertical-align: top;
	}
	@container (max-width: 860px) {
		table,
		tr:global([inert]) {
			table-layout: auto;
		}
		.unpaired :is(th, td):nth-child(6) {
			width: 0;
			padding-right: 0;
		}
		.unpaired .slot {
			width: 0;
		}
	}
	</style>
