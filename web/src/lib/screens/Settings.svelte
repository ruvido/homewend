<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- C4: the plan (LC1, LC1d), where the photos go, how the window looks, each
     account's cookies. -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import type { IconName } from '#lib/icons.js';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { bytes } from '#lib/format.js';
	import { text } from '#lib/strings.js';
	import { theme, setTheme } from '#lib/theme.svelte.js';
	import { app, refresh, sidebarOf, personOfAccount } from '#lib/app.svelte.js';
	import { getLibrary, getVersion, logout, putLibrary, type Theme } from '#lib/api.js';
	import SecondaryButton from '#lib/components/SecondaryButton.svelte';
	import Avatar from '#lib/components/Avatar.svelte';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import PlanDialog from '#lib/components/PlanDialog.svelte';
	import RestoreDialog from '#lib/components/RestoreDialog.svelte';
	import { dayOf as on, daysLeft, planAction } from '#lib/license.js';
	import { plan, lookLicense } from '#lib/license.svelte.js';
	import { swap } from '#lib/motion.js';

	const choices: { value: Theme; label: string; icon: IconName }[] = [
		{ value: 'system', label: text.themeSystem, icon: 'display' },
		{ value: 'light', label: text.themeLight, icon: 'sun' },
		{ value: 'dark', label: text.themeDark, icon: 'moon' }
	];

	let dir = $state('');
	let free = $state(0);
	let version = $state('');
	const accounts = $derived(app.overview ? sidebarOf(app.overview).accounts : []);

	// Buy or the kit alone (LC1b, LC2), and Restore (LC3).
	let open = $state<'' | 'buy' | 'kit' | 'restore'>('');
	const l = $derived(plan.license);
	const line = $derived.by(() => {
		if (!l || l.plan === 'none') return '';
		const phones = text.planPhones(l.phones?.length ?? 0, l.seats);
		if (l.plan === 'beta') return `${text.betaFree} · ${phones}`;
		if (l.state === 'expired') return l.expires ? text.endedOn(on(l.expires)) : '';
		if (l.plan === 'trial' && l.expires) return `${text.daysLeft(daysLeft(l.expires))} · ${phones}`;
		if (l.expires) return `${text.renews(on(l.expires))} · ${phones}`;
		return phones;
	});
	const action = $derived(planAction(l));

	// The page has no line for a failure: an engine that does not answer
	// leaves what was shown.
	onMount(async () => {
		lookLicense();
		try {
			({ dir, free } = await getLibrary());
			version = (await getVersion()).version;
		} catch {}
	});

	async function change() {
		try {
			const picked = await window.shell?.chooseFolder(dir);
			if (picked) {
				await putLibrary(picked);
				({ dir, free } = await getLibrary());
			}
		} catch {}
		await refresh();
	}

	async function purge(id: string) {
		try {
			await logout(id);
		} catch {}
		await refresh();
		if ((app.overview?.accounts.length ?? 0) === 0) goto('/');
	}
</script>

<div class="page">
	<h1>{text.settingsTitle}</h1>

	<section>
		<h2>{text.plan}</h2>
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
	</section>

	<section>
		<h2>{text.library}</h2>
		<div class="card">
			<div class="item">
				<div class="text">
					<h3>{text.whereTheyGo}</h3>
					<p class="mono">{dir || text.noLibraryYet}</p>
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
				<div class="segments" role="radiogroup" aria-label={text.theme}>
					{#each choices as c (c.value)}
						<button
							role="radio"
							aria-checked={theme.value === c.value}
							class:on={theme.value === c.value}
							onclick={() => setTheme(c.value)}><Icon name={c.icon} size={14} />{c.label}</button
						>
					{/each}
				</div>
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
	.segments {
		display: flex;
		gap: 2px;
		padding: 2px;
		border-radius: 8px;
		background: var(--soft);
		border: 1px solid var(--border);
	}
	.segments button {
		height: 28px;
		padding: 0 12px;
		display: flex;
		align-items: center;
		gap: 6px;
		border-radius: 6px;
		font-size: var(--text-callout);
		font-weight: 500;
		color: var(--text);
	}
	.segments button :global(svg) {
		color: var(--muted);
	}
	.segments button.on {
		background: var(--surface);
		box-shadow: 0 1px 2px #0a0a1a1f;
		color: var(--fg);
		font-weight: 600;
	}
	.segments button.on :global(svg) {
		color: var(--fg);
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
