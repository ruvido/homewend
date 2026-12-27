<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- C4: the plan (LC1, LC1d), where the photos go, how the window looks, each
     account's cookies. -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import type { IconName } from '#lib/icons.js';
	import { onMount } from 'svelte';
	import { bytes } from '#lib/format.js';
	import { text } from '#lib/strings.js';
	import { theme, setTheme } from '#lib/theme.svelte.js';
	import { app, refresh, sidebarOf, personOfAccount } from '#lib/app.svelte.js';
	import { getLibrary, getVersion, logout, putLibrary, type Theme } from '#lib/api.js';
	import SecondaryButton from '#lib/components/SecondaryButton.svelte';
	import Segmented from '#lib/components/Segmented.svelte';
	import Avatar from '#lib/components/Avatar.svelte';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import PlanDialog from '#lib/components/PlanDialog.svelte';
	import RestoreDialog from '#lib/components/RestoreDialog.svelte';
	import { dayOf as on, daysLeft, ON_SALE, planAction } from '#lib/license.js';
	import { plan, lookLicense, onSale } from '#lib/license.svelte.js';
	import { reveal, swap } from '#lib/motion.js';

	const choices: { value: Theme; label: string; icon: IconName }[] = [
		{ value: 'system', label: text.themeSystem, icon: 'display' },
		{ value: 'light', label: text.themeLight, icon: 'sun' },
		{ value: 'dark', label: text.themeDark, icon: 'moon' }
	];

	let dir = $state('');
	let free = $state(0);
	// The folder chosen last, when it could not be taken.
	let refused = $state('');
	let version = $state('');
	const accounts = $derived(app.overview ? sidebarOf(app.overview).accounts : []);

	// Buy or the kit alone (LC1b, LC2), and Restore (LC3).
	let open = $state<'' | 'buy' | 'kit' | 'restore'>('');
	const l = $derived(plan.license);
	const line = $derived.by(() => {
		if (!l || l.plan === 'none') return '';
		const people = text.planPeople(l.phones?.length ?? 0, l.seats);
		// The strip above says the beta is free, when it has a day to say.
		if (l.plan === 'beta') return l.expires ? people : `${text.betaFree} · ${people}`;
		if (l.state === 'expired') return l.expires ? text.endedOn(on(l.expires)) : '';
		if (l.plan === 'trial' && l.expires) return `${text.daysLeft(daysLeft(l.expires))} · ${people}`;
		if (l.expires) return `${text.renews(on(l.expires))} · ${people}`;
		return people;
	});
	const action = $derived(planAction(l, onSale()));

	// An engine that does not answer leaves what was shown.
	onMount(async () => {
		lookLicense();
		try {
			({ dir, free } = await getLibrary());
			version = (await getVersion()).version;
		} catch {}
	});

	async function change() {
		const picked = await window.shell?.chooseFolder(dir);
		if (!picked) return;
		refused = '';
		try {
			await putLibrary(picked);
			({ dir, free } = await getLibrary());
			lookLicense();
		} catch {
			refused = picked;
		}
		await refresh();
	}

	async function purge(id: string) {
		try {
			await logout(id);
		} catch {}
		await refresh();
	}
</script>

<div class="page">
	<h1>{text.settings}</h1>

	<!-- The plan is the library's: none without a folder for it. -->
	{#if dir}
		<section>
			<h2>{text.plan}</h2>
			{#if !ON_SALE}
				<!-- Nothing on sale yet: what is free now, and what a plan will be for. -->
				<div class="card">
					<div class="item">
						<div class="text">
							<h3>{text.betaFree}</h3>
							<p>{text.betaThen}</p>
						</div>
					</div>
				</div>
			{:else}
			<div class="card">
				<div class="item">
					<!-- LC1d: a plan bought cross-fades over the one before. -->
					<div class="stack">
						{#key `${l?.plan}${l?.state}`}
							<div class="text" in:swap out:swap={{ leaving: true }}>
								<h3>{l ? text.planNames[l.plan] : text.plan}</h3>
								{#if plan.unreached}<p>{text.planUnreached}</p>{:else if line}<p>{line}</p>{/if}
							</div>
						{/key}
					</div>
					{#if action === 'buy' || action === 'renew'}<PrimaryButton onclick={() => (open = 'buy')}>{action === 'renew' ? text.renew : text.buy}</PrimaryButton>
					{:else if action === 'manage'}<SecondaryButton onclick={() => window.open(l?.manage ?? '', '_blank')}>{text.manage}</SecondaryButton>{/if}
				</div>
				<div class="item">
					<div class="text">
						<h3>{text.recoveryKit}</h3>
						<p>{text.recoveryKitDesc}</p>
					</div>
					<SecondaryButton onclick={() => (open = 'kit')}>{text.saveKit}</SecondaryButton>
				</div>
				<div class="item">
					<div class="text">
						<h3>{text.restorePlan}</h3>
						<p>{text.restorePlanDesc}</p>
					</div>
					<SecondaryButton onclick={() => (open = 'restore')}>{text.restoreOpen}</SecondaryButton>
				</div>
			</div>
			{/if}
		</section>
	{/if}

	<section>
		<h2>{text.library}</h2>
		<div class="card">
			<div class="item">
				<div class="text">
					<h3>{text.libraryFolder}</h3>
					<p class="mono">{dir || text.noLibraryYet}</p>
					{#if refused}<p class="failed" in:reveal>{text.placeRefused(refused)}</p>{/if}
				</div>
				{#if dir && free}<span class="free">{text.free(bytes(free))}</span>{/if}
				<SecondaryButton onclick={change}>{dir ? text.change : text.chooseFolder}</SecondaryButton>
			</div>
		</div>
	</section>

	<section>
		<h2>{text.appearance}</h2>
		<div class="card">
			<div class="item">
				<div class="text">
					<h3>{text.theme}</h3>
					<p>{text.themeDesc}</p>
				</div>
				<Segmented label={text.theme} options={choices} bind:selected={() => theme.value, setTheme} />
			</div>
		</div>
	</section>

	<section>
		<h2>{text.privacy}</h2>
		<div class="card">
			<div class="item">
				<div class="text">
					<h3>{text.googleCookies}</h3>
					<p>{text.googleCookiesDesc}</p>
				</div>
			</div>
			{#each accounts as a (a.id)}
				<div class="item account">
					<Avatar account={a} index={personOfAccount(a.id)} />
					<div class="text">
						<h3>{a.email}</h3>
					</div>
					<button class="danger" onclick={() => purge(a.id)}><Icon name="trash" size={14} />{text.purge}</button>
				</div>
			{/each}
		</div>
	</section>

	<section>
		<h2>{text.about}</h2>
		<div class="card">
			<div class="item">
				<div class="text">
					<h3>Homewend {version}</h3>
					<p>{text.aboutDesc}</p>
				</div>
				<a class="link" href="https://github.com/ruvido/homewend" target="_blank" rel="noreferrer"
					><Icon name="code-slash" size={14} />{text.sourceCode}</a
				>
			</div>
		</div>
	</section>
</div>

{#if open === 'buy' || open === 'kit'}<PlanDialog kit={open === 'kit'} onclose={() => ((open = ''), lookLicense())} />{/if}
{#if open === 'restore'}<RestoreDialog onclose={() => (open = '')} />{/if}

<style>
	:global(.narrow) .page {
		padding: 24px;
	}
	.page {
		padding: 32px 40px 40px;
		display: flex;
		flex-direction: column;
		gap: 32px;
	}
	h1 {
		font-size: var(--text-display);
		font-weight: 700;
		color: var(--fg);
	}
	section {
		width: 720px;
		max-width: 100%;
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	h2 {
		font-size: var(--text-subheadline);
		font-weight: 600;
		letter-spacing: 0.8px;
		color: var(--faint);
	}
	.card {
		border: 1px solid var(--border);
		border-radius: 12px;
	}
	/* A narrow window puts the control under its words, instead of squeezing
	   the words into a column. */
	.item {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 12px 24px;
		padding: 16px 24px;
	}
	.item + .item {
		border-top: 1px solid var(--line);
	}
	.item.account {
		gap: 12px;
		padding: 12px 24px;
	}
	.stack {
		flex: 1 1 var(--size-setting-text);
		display: grid;
	}
	.stack > .text {
		grid-area: 1 / 1;
	}
	.text {
		flex: 1 1 var(--size-setting-text);
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 4px;
	}
	h3 {
		font-size: var(--text-body);
		font-weight: 600;
		color: var(--fg);
	}
	p {
		font-size: var(--text-callout);
		line-height: 1.5;
		color: var(--muted);
	}
	.mono {
		font-family: var(--font-mono);
		overflow-wrap: anywhere;
		user-select: text;
	}
	.danger,
	.link {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		font-size: var(--text-callout);
		font-weight: 600;
		text-decoration: none;
		white-space: nowrap;
	}
	.danger {
		height: 40px;
		padding: 0 16px;
		border: 1px solid var(--border);
		border-radius: 12px;
		color: var(--err);
	}
	.free {
		color: var(--ok);
		font-size: var(--text-callout);
	}
	.link {
		height: 40px;
		padding: 0 16px;
		border: 1px solid var(--border);
		border-radius: 12px;
		color: var(--accent);
	}
</style>
