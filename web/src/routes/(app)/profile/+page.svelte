<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- Asked once, after a new account signs in: whose photos it holds, the
     folder of the library they go in. The address's name is proposed. -->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError, putProfile } from '#lib/api.js';
	import { app, refresh } from '#lib/app.svelte.js';
	import { chooseUrl } from '#lib/places.js';
	import { text } from '#lib/strings.js';
	import Foot from '#lib/components/Foot.svelte';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import StepPage from '#lib/components/StepPage.svelte';

	// From the address, which may change under the same page: a second new
	// account comes here while the first's question is still open.
	const id = $derived(page.url.searchParams.get('account') ?? '');
	const account = $derived(app.overview?.accounts.find((a) => a.id === id));
	let name = $state('');
	let failed = $state('');

	// The address's name is proposed once for each account; the person may
	// clear it.
	let proposedFor = '';
	$effect(() => {
		if (account && proposedFor !== account.id) {
			name = account.profile;
			failed = '';
			proposedFor = account.id;
		}
	});
	async function save(e: SubmitEvent) {
		e.preventDefault();
		failed = '';
		if (!name.trim()) return void (failed = text.profileEmpty);
		try {
			await putProfile(id, name.trim());
			await refresh();
			goto(chooseUrl(id), { replaceState: true });
		} catch (e) {
			// No account to name: it signed out, or its folder went.
			failed = e instanceof ApiError && e.status === 404 ? text.accountGone : e instanceof ApiError && e.status === 422 ? text.profileCase : e instanceof ApiError && e.status === 400 ? text.badProfile : text.markFailed;
		}
	}
</script>

<form onsubmit={save}>
	<StepPage title={text.askProfile} lead={text.askProfileLead(account?.email ?? '')}>
		<label>
			<span>{text.askProfileField}</span>
			<!-- svelte-ignore a11y_autofocus -->
			<input bind:value={name} oninput={() => (failed = '')} autofocus spellcheck="false" autocomplete="off" />
		</label>
		{#snippet foot()}
			<Foot hint={failed} err><PrimaryButton>{text.continue}</PrimaryButton></Foot>
		{/snippet}
	</StepPage>
</form>

<style>
	form {
		height: 100%;
	}
	label {
		width: 440px;
		max-width: 100%;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	label span {
		font-size: var(--text-callout);
		font-weight: 600;
		color: var(--fg);
	}
	input {
		height: 40px;
		padding: 0 12px;
		border: 1px solid var(--border);
		border-radius: 8px;
		background: var(--surface);
		color: var(--fg);
		font: inherit;
		user-select: text;
	}
	input:focus {
		outline: none;
		border-color: var(--accent);
	}
</style>
