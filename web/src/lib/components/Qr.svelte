<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- A QR code of value, as large as its box, in the text's colour, with its
     quiet zone. -->
<script lang="ts">
	import QRCode from 'qrcode';

	let { value }: { value: string } = $props();
	// No value yet: the square stays, empty, so nothing moves when it comes.
	const qr = $derived(value ? QRCode.create(value, { errorCorrectionLevel: 'M' }).modules : null);
	// The dark modules, one rect each, in the code's own units.
	const dark = $derived.by(() => {
		const cells: { x: number; y: number }[] = [];
		if (qr) for (let y = 0; y < qr.size; y++) for (let x = 0; x < qr.size; x++) if (qr.get(y, x)) cells.push({ x, y });
		return cells;
	});
</script>

<svg viewBox="-2 -2 {(qr?.size ?? 21) + 4} {(qr?.size ?? 21) + 4}" shape-rendering="crispEdges" aria-hidden="true">
	{#each dark as c (`${c.x},${c.y}`)}<rect x={c.x} y={c.y} width="1" height="1" />{/each}
</svg>

<style>
	svg {
		width: 100%;
		height: 100%;
		display: block;
		fill: currentColor;
	}
</style>
