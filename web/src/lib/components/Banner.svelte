<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- D1: when Homewend needs the person, one strip under the titlebar. -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import Strip from './Strip.svelte';
	import type { JobState } from '#lib/api.js';
	import { bytes } from '#lib/format.js';
	import { app, resumeJob, signInAgain, signingInAgain } from '#lib/app.svelte.js';
	import { chooseUrl } from '#lib/places.js';
	import { part } from '#lib/job.js';
	import { text } from '#lib/strings.js';

	import { onMount } from 'svelte';
	import { getLibrary, putLibrary } from '#lib/api.js';

	let { account, email, job }: { account: string; email: string; job: JobState } = $props();
	let dir = $state('');
	onMount(async () => (dir = (await getLibrary()).dir));

	const kind = $derived(
		job.stage === 'first-download' && job.running
			? 'password'
			: job.problem === 'signed-out'
				? 'signed-out'
				: job.problem === 'no-space'
					? 'no-space'
					: job.problem === 'expired'
						? 'expired'
						: job.retry
							? 'network'
							: job.finished
								? 'finished'
								: ''
	);

	// The download's own page says these two itself.
	const said = $derived(page.url.pathname === '/bringing' && (kind === 'password' || kind === 'finished'));

	// Closed until it goes: the next time it comes, it shows again.
	$effect(() => {
		if (!kind) app.stripClosed = '';
	});

	const again = signingInAgain(() => account);
	// The library moves to the folder picked, and the download carries on
	// there. If it cannot, the strip still says what stops it.
	async function chooseFolder() {
		const picked = await window.shell?.chooseFolder(dir);
		if (!picked) return;
		try {
			dir = (await putLibrary(picked)).dir;
			await resumeJob(account, job);
		} catch {}
	}
</script>

{#if kind && !said && app.stripClosed !== kind}
	{@const tone = kind === 'no-space' || kind === 'expired' ? 'err' : kind === 'signed-out' || kind === 'network' ? 'warn' : kind === 'finished' ? 'ok' : 'accent'}
	{@const total = job.years.reduce((n, y) => n + y.arrived, 0).toLocaleString('en')}
	{@const [title, detail] =
		kind === 'password'
			? [text.bannerPassword(email), text.bannerPasswordDesc]
			: kind === 'signed-out'
				? [text.bannerSignedOut(email), again.here ? text.signingIn : again.failed ? text.signInFailed : text.bannerSignedOutDesc(job.of > 0 ? part(job).n : 0)]
				: kind === 'no-space'
					? [text.bannerNoSpace, text.bannerNoSpaceDesc(bytes(job.need ?? 0), bytes(job.free ?? 0))]
					: kind === 'expired'
						? [text.bannerExpired(email), text.bannerExpiredDesc]
						: kind === 'network'
							? [text.bannerNetwork, text.bannerNetworkDesc]
							: [text.bannerFinished(email, total), text.bannerFinishedDesc(dir)]}
	{@const [action, onaction] =
		kind === 'signed-out'
			? again.busy
				? [undefined, undefined]
				: [text.signInAgain, () => signInAgain(account)]
			: kind === 'no-space'
				? [text.chooseAnotherFolder, chooseFolder]
				: kind === 'expired'
					? [text.downloadAgain, () => goto(job.year ? chooseUrl(account, job.year) : chooseUrl(account))]
					: kind === 'finished'
						? [text.seeLibraryNow, () => ((app.stripClosed = kind), goto('/library'))]
						: [undefined, undefined]}
	<Strip {tone} {title} {detail} {action} {onaction}>
		{#snippet icon()}
			{#if kind === 'password' || kind === 'signed-out'}<Icon name="key" size={18} />
			{:else if kind === 'no-space'}<Icon name="hdd" size={18} />
			{:else if kind === 'expired'}<Icon name="calendar-x" size={18} />
			{:else if kind === 'network'}<Icon name="wifi-off" size={18} />
			{:else}<Icon name="check-circle" size={18} />{/if}
		{/snippet}
	</Strip>
{/if}
