<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- C2: another Google account, signed in in the system browser like the first. -->
<script lang="ts">
	import { signingHere, signInNew } from '#lib/app.svelte.js';
	import { text } from '#lib/strings.js';
	import Foot from '#lib/components/Foot.svelte';
	import GoogleButton from '#lib/components/GoogleButton.svelte';
	import StepPage from '#lib/components/StepPage.svelte';

	const signing = signingHere();
</script>

<StepPage title={text.addAccount} lead={signing.failed ? '' : signing.line}>
	{#snippet foot()}
		<Foot hint={signing.failed} err>
			<GoogleButton waiting={signing.waiting} disabled={signing.busy} onclick={signInNew} />
		</Foot>
	{/snippet}
</StepPage>
