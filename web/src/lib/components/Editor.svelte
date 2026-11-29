<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- ED2–ED12: the editor, in the viewer's place. The photo drawn live by the
     GPU; what Save keeps is drawn again by the engine, and a phone hears it. -->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import Icon from './Icon.svelte';
	import Dialog from './Dialog.svelte';
	import PrimaryButton from './PrimaryButton.svelte';
	import SecondaryButton from './SecondaryButton.svelte';
	import ContextMenu, { type MenuItem } from './ContextMenu.svelte';
	import { swap } from '#lib/motion.js';
	import { autoOf, getEdit, getSettings, pictureOf, putSettings, saveEdits, type GridPhoto, type Preset, type Shown } from '#lib/api.js';
	import { Developer, dragged, fitted, flipped, frameOf, readEdit, same, shaped, shapes, tools, turnedLeft, writeEdit, type Edit, type Tool } from '#lib/develop.js';
	import { text } from '#lib/strings.js';
	import { kept as keptAt } from '#lib/format.js';

	let { photo, taken, onclose }: { photo: GridPhoto; taken: string; onclose: (now?: Shown) => void } = $props();

	const tabs = ['adjust', 'crop', 'presets'] as const;
	let tab = $state<(typeof tabs)[number]>('adjust');
	// The edit as it stands, as it was opened, the steps Undo walks back and
	// those Redo walks forward again; a new change forgets the second.
	let edit = $state.raw<Edit>(readEdit(null));
	let kept = $state.raw<Edit>(readEdit(null));
	let past = $state.raw<Edit[]>([]);
	let future = $state.raw<Edit[]>([]);
	// A slider, a frame or the strength being moved: what was there before it.
	let moving = $state.raw<Edit | null>(null);
	// The turn the computer gave the photo, drawn while it has no edit.
	let turn = 0;
	let held = $state(false);
	let saving = $state(false);
	let failed = $state('');
	let ready = $state(false);

	const changed = $derived(ready && !same(edit, kept));

	function step(to: Edit) {
		past = [...past, edit];
		future = [];
		show(to);
	}
	// What the photo shows now: whatever preset was on, and Original, let go.
	function show(to: Edit) {
		edit = to;
		on = null;
		held = false;
	}
	// The first change of a move; one of the strength keeps the preset on.
	function begin(strength = false) {
		moving ??= edit;
		held = false;
		if (!strength) on = null;
	}
	function end() {
		if (moving && !same(moving, edit)) {
			past = [...past, moving];
			future = [];
		}
		moving = null;
	}
	function undo() {
		if (!past.length) return;
		future = [...future, edit];
		show(past[past.length - 1]);
		past = past.slice(0, -1);
	}
	function redo() {
		if (!future.length) return;
		past = [...past, edit];
		show(future[future.length - 1]);
		future = future.slice(0, -1);
	}
	function setTool(t: Tool, v: number) {
		begin();
		edit = { ...edit, adjust: { ...edit.adjust, [t]: v } };
	}

	let canvas = $state<HTMLCanvasElement>();
	let stageW = $state(0);
	let stageH = $state(0);
	let dev: Developer | undefined;
	let W = $state(0);
	let H = $state(0);
	onMount(() => {
		let left = false;
		(async () => {
			try {
				// The photo as the engine edits it: its preview with no edit, upright.
				const [blob, now] = await Promise.all([
					fetch(pictureOf({ ...photo, edit: undefined }, 'preview')).then((r) => {
						if (!r.ok) throw new Error(r.statusText);
						return r.blob();
					}),
					getEdit(photo)
				]);
				const bmp = await createImageBitmap(blob, { colorSpaceConversion: 'none', premultiplyAlpha: 'none' });
				if (left || !canvas) return;
				dev = new Developer(canvas);
				dev.setPhoto(bmp);
				[W, H] = [bmp.width, bmp.height];
				turn = now.turn;
				edit = kept = readEdit(now.value, turn);
				versions = now.versions.map((v) => ({ at: v.at, edit: readEdit(v.value) })).reverse();
				ready = true;
			} catch (e) {
				failed = e instanceof Error && e.message === 'no WebGL 2' ? text.noEditor : text.notOpened;
			}
		})();
		getSettings().then((s) => (presets = s.presets ?? [])).catch(() => {});
		return () => (left = true);
	});

	// Drawn once a frame at most, with the newest values: a fast slider skips values, never frames.
	const shown = $derived(held ? readEdit(null, turn) : edit);
	const cropping = $derived(tab === 'crop' && !held);
	const density = typeof devicePixelRatio === 'number' ? devicePixelRatio : 1;
	// While something moves, at most moved px a frame: the drag keeps its frames; let go, it is drawn sharp.
	// shortcut: half a million px, measured at 60 fps with every tool on an Intel HD 3000 (28/11); tune on other GPUs.
	const moved = 500_000;
	// The canvas: the frame fitted to the stage, or the whole stage while cropping.
	const box = $derived.by(() => {
		if (!W || !stageW || !stageH) return { w: 0, h: 0 };
		if (cropping) return { w: stageW, h: stageH };
		const f = frameOf(shown.crop, W, H);
		const s = Math.min(stageW / f.fw, stageH / f.fh);
		return { w: Math.round(f.fw * s), h: Math.round(f.fh * s) };
	});
	const dpr = $derived(moving && box.w ? Math.min(density, Math.sqrt(moved / (box.w * box.h))) : density);
	let frame = 0;
	$effect(() => {
		const e = shown, c = cropping, b = box, d = dpr;
		if (!ready || !canvas || !b.w) return;
		untrack(() => {
			// Set only when it changes: set at all, the canvas is cleared and made again.
			const w = Math.round(b.w * d), h = Math.round(b.h * d);
			if (canvas!.width !== w) canvas!.width = w;
			if (canvas!.height !== h) canvas!.height = h;
			cancelAnimationFrame(frame);
			frame = requestAnimationFrame(() => dev?.draw(e, c));
		});
	});
	// While cropping: the frame on the stage, in its px.
	const cropRect = $derived.by(() => {
		if (!cropping || !ready || !dev || !box.w) return null;
		const v = dev.cropView(edit, Math.round(box.w * dpr), Math.round(box.h * dpr));
		const f = v.frame;
		// S a css px.
		const k = v.k * dpr;
		return { x: (f.centre[0] - f.fw / 2 - v.o[0]) / k, y: (f.centre[1] - f.fh / 2 - v.o[1]) / k, w: f.fw / k, h: f.fh / k, k };
	});

	// A frame dragged: by its middle it moves, by a side or a corner that side moves.
	let drag: { x: number; y: number; hx: number; hy: number; from: Edit; k: number } | null = null;
	function grab(e: PointerEvent, hx: number, hy: number) {
		if (!cropRect) return;
		e.stopPropagation();
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
		drag = { x: e.clientX, y: e.clientY, hx, hy, from: edit, k: cropRect.k };
		begin();
	}
	function pull(e: PointerEvent) {
		if (!drag) return;
		const d: [number, number] = [(e.clientX - drag.x) * drag.k, (e.clientY - drag.y) * drag.k];
		edit = { ...edit, crop: dragged(drag.from.crop, W, H, drag.hx, drag.hy, d) };
	}
	function letGo() {
		if (!drag) return;
		drag = null;
		end();
	}
	const crop = (to: Edit['crop']) => step({ ...edit, crop: to });

	// Presets: the one on, its strength, and the tools before it.
	let presets = $state<Preset[]>([]);
	let on = $state<{ id: string; strength: number; before: Edit['adjust'] } | null>(null);
	function withPreset(p: Preset, strength: number, before: Edit['adjust']): Edit {
		const adjust = { ...before };
		for (const t of tools) {
			const from = before[t] ?? 0;
			adjust[t] = from + Math.round(((p.adjust[t] ?? 0) - from) * strength / 100);
		}
		return { ...edit, adjust };
	}
	function pick(p: Preset) {
		const before = on ? on.before : edit.adjust;
		step(withPreset(p, 100, before));
		on = { id: p.id, strength: 100, before };
	}
	function strengthTo(v: number) {
		const p = presets.find((x) => x.id === on?.id);
		if (!p || !on) return;
		begin(true);
		on = { ...on, strength: v };
		edit = withPreset(p, v, on.before);
	}
	let naming = $state<string | null>(null);
	let deleting = $state<Preset | null>(null);
	async function keepPresets(list: Preset[]) {
		try {
			presets = (await putSettings({ presets: list })).presets ?? [];
		} catch {
			failed = text.notSaved;
		}
	}
	function remove(id: string) {
		deleting = null;
		if (on?.id === id) on = null;
		keepPresets(presets.filter((x) => x.id !== id));
	}
	function savePreset() {
		const name = naming?.trim();
		if (!name) return;
		naming = null;
		keepPresets([...presets, { id: crypto.randomUUID(), name, adjust: Object.fromEntries(tools.map((t) => [t, edit.adjust[t] ?? 0])) }]);
	}

	// Auto, as on the phone: the light tools it reads for the photo under its
	// crop; pressed again while they are as it set them, they go back.
	let auto = $state.raw<{ from: Edit['adjust']; to: Edit['adjust'] } | null>(null);
	const isOn = (a: Edit['adjust']) => Object.entries(a).every(([t, v]) => (edit.adjust[t as Tool] ?? 0) === v);
	const autoOn = $derived(!!auto && isOn(auto.to));
	let measuring = false;
	// What was said goes with the next change, as on the phone.
	$effect(() => {
		void edit;
		untrack(() => {
			failed = '';
			nothing = false;
		});
	});
	// Said for a while, as the phone does, when Auto would change nothing.
	let nothing = $state(false);
	const saidFor = 2000;
	async function toggleAuto() {
		if (!ready || measuring || saving) return;
		if (auto && autoOn) {
			step({ ...edit, adjust: { ...edit.adjust, ...auto.from } });
			auto = null;
			return;
		}
		measuring = true;
		try {
			const to = (await autoOf(photo, writeEdit(edit, turn))) as Edit['adjust'];
			if (saving) return;
			if (isOn(to)) {
				nothing = true;
				setTimeout(() => (nothing = false), saidFor);
				return;
			}
			const from = Object.fromEntries(Object.keys(to).map((t) => [t, edit.adjust[t as Tool] ?? 0]));
			step({ ...edit, adjust: { ...edit.adjust, ...to } });
			auto = { from, to };
		} catch {
			failed = text.autoFailed;
		} finally {
			measuring = false;
		}
	}

	// Versions (ED7): every edit the photo was given, newest first. The menu:
	// Now while the edit is none of them, each version, Original; the one
	// shown checked. One picked is a step Undo takes back; Save keeps it.
	let versions: { at: number; edit: Edit }[] = [];
	let versionsAt = $state<HTMLElement | null>(null);
	function versionItems(): MenuItem[] {
		const original = readEdit(null, turn);
		const shown = versions.find((v) => same(v.edit, edit));
		const item = (label: string, e: Edit, icon: MenuItem['icon'], on: boolean): MenuItem => ({ label, icon: on ? 'check-lg' : icon, run: () => {
			if (!same(e, edit)) step(e);
		} });
		const now = same(edit, original) || shown ? [] : [item(text.now, edit, 'clock-history', true)];
		// Two kept in one minute are told apart by their seconds.
		const minutes = versions.map((v) => keptAt(new Date(v.at)));
		const label = (v: { at: number }, i: number) => (minutes.indexOf(minutes[i]) !== minutes.lastIndexOf(minutes[i]) ? keptAt(new Date(v.at), true) : minutes[i]);
		return [...now, ...versions.map((v, i) => item(label(v, i), v.edit, 'clock-history', v === shown)), item(text.original, original, 'image', same(edit, original))];
	}

	async function save() {
		if (!changed || saving) return;
		saving = true;
		failed = '';
		try {
			const [now] = await saveEdits([photo], [writeEdit(edit, turn)]);
			onclose(now);
		} catch {
			// The edit stays, to try again.
			failed = text.notSaved;
		} finally {
			saving = false;
		}
	}

	function key(e: KeyboardEvent) {
		// A dialog or the Versions menu has the keys.
		if (naming !== null || deleting || versionsAt) return;
		const mod = e.metaKey || e.ctrlKey;
		// Redo is ⇧⌘Z on a Mac, Ctrl+Y or Ctrl+Shift+Z elsewhere.
		if (mod && (e.key.toLowerCase() === 'y' || (e.shiftKey && e.key.toLowerCase() === 'z'))) {
			e.preventDefault();
			redo();
		} else if (mod && e.key.toLowerCase() === 'z') {
			e.preventDefault();
			undo();
		} else if (mod && e.key.toLowerCase() === 'u') {
			// Auto Tone's key in Lightroom Classic.
			e.preventDefault();
			toggleAuto();
		} else if (mod && e.key.toLowerCase() === 's') {
			e.preventDefault();
			save();
		} else if (e.key === '\\' && !mod && !(e.target instanceof HTMLInputElement && e.target.type === 'text')) {
			// The before and after key of desktop editors.
			e.preventDefault();
			held = !held;
		} else if (e.key === 'Escape') {
			e.preventDefault();
			onclose();
		}
	}
	// A slider by the keys: ← → one, with Shift ten; each press one step of Undo.
	function nudge(e: KeyboardEvent, t: Tool, lo: number) {
		const by = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1 }[e.key];
		if (!by || !e.shiftKey) return;
		e.preventDefault();
		step({ ...edit, adjust: { ...edit.adjust, [t]: Math.max(lo, Math.min(100, (edit.adjust[t] ?? 0) + 10 * by)) } });
	}
	const signed = (v: number) => (v > 0 ? `+${v}` : `${v}`);
	const degrees = (half: number) => (half > 0 ? '+' : half < 0 ? '−' : '') + Math.abs(half) / 2 + '°';
</script>

<svelte:window onkeydown={key} />

<div class="editor" data-theme="dark" in:swap out:swap={{ leaving: true }}>
	<header>
		<button class="pill" title={text.withKey(text.cancel, text.keys.esc)} onclick={() => onclose()}>{text.cancel}</button>
		<div class="meta"><b>{taken}</b><span>{photo.name}</span></div>
		{#if failed}<span class="failed">{failed}</span>{/if}
		<button class="pill" aria-pressed={held} title={text.withKey(text.original, text.keys.original)} onclick={() => (held = !held)}>{text.original}</button>
		<button class="pill icon" aria-label={text.undo} title={text.withKey(text.undo, text.keys.undo)} disabled={!past.length} onclick={undo}><Icon name="arrow-90deg-left" size={16} /></button>
		<button class="pill icon" aria-label={text.versions} title={text.versions} aria-haspopup="menu" aria-expanded={!!versionsAt} disabled={!ready} onclick={(e) => (versionsAt = versionsAt ? null : e.currentTarget)}><Icon name="clock-history" size={16} /></button>
		<button class="pill accent" title={text.withKey(text.save, text.keys.save)} disabled={!changed || saving} onclick={save}>{text.save}</button>
	</header>
	<div class="body">
		<div class="stage" bind:clientWidth={stageW} bind:clientHeight={stageH}>
			<canvas
				bind:this={canvas}
				class:ready
				style:width="{box.w}px"
				style:height="{box.h}px"
			></canvas>
			{#if held || nothing}<span class="pill note" in:swap out:swap={{ leaving: true }}>{held ? text.original : text.nothingToChange}</span>{/if}
			{#if cropRect}
				<div
					class="frame"
					in:swap
					style:left="{(stageW - box.w) / 2 + cropRect.x}px"
					style:top="{(stageH - box.h) / 2 + cropRect.y}px"
					style:width="{cropRect.w}px"
					style:height="{cropRect.h}px"
					onpointerdown={(e) => grab(e, 0, 0)}
					onpointermove={pull}
					onpointerup={letGo}
					onpointercancel={letGo}
					role="presentation"
				>
					{#each [[-1, -1], [0, -1], [1, -1], [-1, 0], [1, 0], [-1, 1], [0, 1], [1, 1]] as [hx, hy] (`${hx},${hy}`)}
						<i class="handle" class:corner={hx && hy} style:left="{50 + 50 * hx}%" style:top="{50 + 50 * hy}%" style:cursor={hx && hy ? (hx === hy ? 'nwse-resize' : 'nesw-resize') : hx ? 'ew-resize' : 'ns-resize'} onpointerdown={(e) => grab(e, hx, hy)} onpointermove={pull} onpointerup={letGo} onpointercancel={letGo} role="presentation"></i>
					{/each}
				</div>
			{/if}
		</div>
		<aside>
			<div class="segmented" role="tablist">
				{#each tabs as t (t)}
					<button role="tab" aria-selected={tab === t} onclick={() => (tab = t)}>{text[t]}</button>
				{/each}
			</div>
			{#if tab === 'adjust'}
				<button class="pill auto" aria-pressed={autoOn} title={text.withKey(text.auto, text.keys.auto)} disabled={!ready} onclick={toggleAuto}><Icon name="magic" size={14} />{text.auto}</button>
				{#each tools as t (t)}
					{@const lo = t === 'BlackWhite' ? 0 : -100}
					{@const v = edit.adjust[t] ?? 0}
					<label class="slider" class:set={v !== 0} style:--at="{((v - lo) / (100 - lo)) * 100}%" style:--zero="{(-lo / (100 - lo)) * 100}%">
						<span>{text.tools[t]}</span><b>{lo ? signed(v) : v}</b>
						<input type="range" min={lo} max="100" step="1" value={v} disabled={!ready} onkeydown={(e) => nudge(e, t, lo)} oninput={(e) => setTool(t, +e.currentTarget.value)} onchange={end} ondblclick={() => step({ ...edit, adjust: { ...edit.adjust, [t]: 0 } })} />
					</label>
				{/each}
			{:else if tab === 'crop'}
				<div class="chips">
					{#each shapes as s (s)}
						<button aria-pressed={edit.crop.shape === s} onclick={() => crop(shaped(edit.crop, s, W, H))}>{text.shapes[s]}</button>
					{/each}
				</div>
				{@const a = edit.crop.angle}
				<label class="slider" class:set={a !== 0} style:--at="{((a + 90) / 180) * 100}%" style:--zero="50%">
					<span>{text.straighten}</span><b>{degrees(a)}</b>
					<input type="range" min="-90" max="90" step="1" value={a} disabled={!ready} oninput={(e) => (begin(), (edit = { ...edit, crop: fitted({ ...edit.crop, angle: +e.currentTarget.value }, W, H) }))} onchange={end} ondblclick={() => crop(fitted({ ...edit.crop, angle: 0 }, W, H))} />
				</label>
				<div class="row">
					<button class="pill" onclick={() => crop(turnedLeft(edit.crop))}><Icon name="arrow-counterclockwise" size={14} />{text.rotate}</button>
					<button class="pill" onclick={() => crop(flipped(edit.crop))}><Icon name="symmetry-vertical" size={14} />{text.flip}</button>
				</div>
			{:else}
				{#if presets.length === 0}<p class="none">{text.noPresets}</p>{/if}
				<div class="presets">
					{#each presets as p (p.id)}
						<div class="preset" class:on={on?.id === p.id}>
							<button class="name" onclick={() => pick(p)}>{p.name}</button>
							<button class="drop" aria-label={text.deleteIt} title={text.deleteIt} onclick={() => (deleting = p)}><Icon name="trash" size={14} /></button>
						</div>
					{/each}
				</div>
				{#if on}
					<label class="slider set" style:--at="{on.strength}%" style:--zero="0%">
						<span>{text.strength}</span><b>{on.strength}%</b>
						<input type="range" min="0" max="100" step="1" value={on.strength} oninput={(e) => strengthTo(+e.currentTarget.value)} onchange={end} />
					</label>
				{/if}
				<button class="pill" disabled={!ready} onclick={() => (naming = '')}><Icon name="plus-lg" size={14} />{text.savePreset}</button>
			{/if}
		</aside>
	</div>
</div>
{#if versionsAt}<ContextMenu items={versionItems()} anchor={versionsAt} below onclose={() => (versionsAt = null)} />{/if}
{#if naming !== null}
	<Dialog title={text.savePreset}>
		<form onsubmit={(e) => (e.preventDefault(), savePreset())}>
			<label class="field"><span>{text.presetName}</span><input bind:value={naming} spellcheck="false" autocomplete="off" /></label>
		</form>
		{#snippet actions()}
			<SecondaryButton onclick={() => (naming = null)}>{text.cancel}</SecondaryButton>
			<PrimaryButton disabled={!naming?.trim()} onclick={savePreset}>{text.save}</PrimaryButton>
		{/snippet}
	</Dialog>
{/if}
{#if deleting}
	{@const p = deleting}
	<Dialog title={text.deletePresetAsk(p.name)}>
		<p class="why">{text.deletePresetWhy}</p>
		{#snippet actions()}
			<SecondaryButton onclick={() => (deleting = null)}>{text.cancel}</SecondaryButton>
			<PrimaryButton danger onclick={() => remove(p.id)}>{text.deleteIt}</PrimaryButton>
		{/snippet}
	</Dialog>
{/if}

<style>
	.editor {
		position: fixed;
		inset: 0;
		z-index: 31;
		-webkit-app-region: no-drag;
		display: flex;
		flex-direction: column;
		background: var(--viewer-bg);
		color: var(--on-photo);
	}
	/* The viewer's header, its pills and its clearance of the window buttons. */
	header {
		display: flex;
		align-items: center;
		gap: var(--space-16);
		padding: var(--space-12) var(--space-16);
		padding-left: calc(env(titlebar-area-x, 0px) + var(--space-16));
		padding-right: calc(100vw - env(titlebar-area-x, 0px) - env(titlebar-area-width, 100vw) + var(--space-16));
	}
	.meta {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.meta b {
		font-size: var(--text-body);
	}
	.meta span {
		font-family: var(--font-mono);
		font-size: var(--text-subheadline);
		color: var(--on-photo-muted);
	}
	.pill {
		height: var(--size-chip);
		padding: 0 var(--space-12);
		display: flex;
		align-items: center;
		justify-content: center;
		gap: var(--space-6);
		border-radius: var(--radius-full);
		background: var(--on-photo-soft);
		color: var(--on-photo);
		font-size: var(--text-callout);
		font-weight: var(--weight-semibold);
		transition: opacity var(--motion-fast) var(--ease-out), background var(--motion-fast) var(--ease-out), filter var(--motion-fast) var(--ease-out);
	}
	.pill[aria-pressed='true'] {
		background: var(--on-photo);
		color: var(--bg);
	}
	/* Under the pointer one step up; a toggle that is on keeps its fill. */
	.pill:hover:not(:disabled):not([aria-pressed='true']):not(.accent) {
		background: var(--on-photo-hover);
	}
	.pill.accent:hover:not(:disabled) {
		filter: brightness(1.06);
	}
	.auto {
		align-self: flex-start;
		flex-shrink: 0;
	}
	.pill.icon {
		width: var(--size-chip);
		padding: 0;
	}
	.pill.accent {
		background: var(--accent);
		color: var(--on-accent);
	}
	.pill:disabled {
		opacity: 0.4;
	}
	.failed {
		color: var(--err);
		font-size: var(--text-body);
	}
	.body {
		flex: 1;
		min-height: 0;
		display: flex;
	}
	.stage {
		flex: 1;
		min-width: 0;
		position: relative;
		margin: 0 var(--space-24) var(--space-24);
		display: grid;
		place-items: center;
		overflow: hidden;
	}
	canvas {
		opacity: 0;
		touch-action: none;
	}
	canvas.ready {
		opacity: 1;
		transition: opacity var(--motion-base) var(--ease-out);
	}
	.note {
		position: absolute;
		top: var(--space-16);
		left: 50%;
		translate: -50% 0;
	}
	/* CropFrame: the thirds, the corners, and around it the photo dimmed. */
	.frame {
		position: absolute;
		box-shadow: 0 0 0 100vmax var(--scrim-photo-mid);
		outline: var(--size-hairline) solid var(--on-photo);
		background:
			linear-gradient(var(--on-photo-muted), var(--on-photo-muted)) 33.33% 0 / var(--size-hairline) 100% no-repeat,
			linear-gradient(var(--on-photo-muted), var(--on-photo-muted)) 66.67% 0 / var(--size-hairline) 100% no-repeat,
			linear-gradient(var(--on-photo-muted), var(--on-photo-muted)) 0 33.33% / 100% var(--size-hairline) no-repeat,
			linear-gradient(var(--on-photo-muted), var(--on-photo-muted)) 0 66.67% / 100% var(--size-hairline) no-repeat;
		cursor: move;
		touch-action: none;
	}
	.handle {
		position: absolute;
		width: var(--space-16);
		height: var(--space-16);
		translate: -50% -50%;
	}
	.handle.corner {
		border: calc(2 * var(--size-stroke)) solid var(--on-photo);
	}
	aside {
		width: var(--size-panel);
		flex-shrink: 0;
		box-sizing: border-box;
		padding: var(--space-16) var(--space-24);
		border-left: var(--size-hairline) solid var(--on-photo-soft);
		display: flex;
		flex-direction: column;
		gap: var(--space-20);
		overflow-y: auto;
	}
	.segmented {
		flex-shrink: 0;
		display: flex;
		padding: var(--space-2);
		height: var(--size-phone-segmented);
		box-sizing: border-box;
		border-radius: var(--radius-full);
		background: var(--on-photo-soft);
	}
	.segmented button {
		flex: 1;
		border-radius: var(--radius-full);
		color: var(--on-photo-muted);
		font-size: var(--text-body);
		transition: background var(--motion-fast) var(--ease-out), color var(--motion-fast) var(--ease-out);
	}
	.segmented button:hover,
	.chips button:hover {
		color: var(--on-photo);
	}
	.segmented button[aria-selected='true'] {
		background: var(--field);
		color: var(--on-photo);
		font-weight: var(--weight-semibold);
	}
	/* Slider: the name, the value, and the track filled from zero to it. */
	.slider {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		row-gap: var(--space-8);
		font-size: var(--text-body);
		color: var(--on-photo-muted);
	}
	.slider.set {
		color: var(--on-photo);
	}
	.slider b {
		font-family: var(--font-mono);
		font-size: var(--text-subheadline);
		font-weight: var(--weight-regular);
		font-variant-numeric: tabular-nums;
	}
	.slider input {
		grid-column: 1 / -1;
		margin: 0;
		height: var(--space-12);
		appearance: none;
		background:
			linear-gradient(var(--on-photo), var(--on-photo)) min(var(--at), var(--zero)) 50% / calc(max(var(--at), var(--zero)) - min(var(--at), var(--zero))) var(--space-4) no-repeat,
			linear-gradient(var(--on-photo-soft), var(--on-photo-soft)) 0 50% / 100% var(--space-4) no-repeat;
		border-radius: var(--radius-full);
		outline: none;
	}
	.slider input::-webkit-slider-thumb {
		appearance: none;
		width: var(--space-12);
		height: var(--space-12);
		border-radius: var(--radius-full);
		background: var(--on-photo);
		transition: box-shadow var(--motion-fast) var(--ease-out);
	}
	.slider input:focus-visible::-webkit-slider-thumb {
		box-shadow: 0 0 0 var(--space-2) var(--accent);
	}
	.chips,
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-4);
	}
	.row {
		gap: var(--space-8);
	}
	.chips button {
		height: var(--size-chip);
		padding: 0 var(--space-12);
		border-radius: var(--radius-full);
		color: var(--on-photo-muted);
		font-size: var(--text-body);
	}
	.chips button[aria-pressed='true'] {
		background: var(--on-photo-soft);
		color: var(--on-photo);
		font-weight: var(--weight-semibold);
	}
	.presets {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.preset {
		height: var(--size-row-single);
		display: flex;
		align-items: center;
		border-radius: var(--radius-8);
	}
	.preset.on {
		background: var(--on-photo-soft);
		font-weight: var(--weight-semibold);
	}
	.preset .name {
		flex: 1;
		min-width: 0;
		height: 100%;
		padding: 0 var(--space-12);
		text-align: left;
		color: var(--on-photo);
		font-size: var(--text-body);
		font-weight: inherit;
	}
	.drop {
		width: var(--size-chip);
		height: var(--size-chip);
		display: grid;
		place-items: center;
		color: var(--on-photo-muted);
		opacity: 0;
		transition: opacity var(--motion-fast) var(--ease-out);
	}
	.preset:hover .drop,
	.drop:focus-visible {
		opacity: 1;
	}
	.none,
	.why {
		color: var(--on-photo-muted);
		font-size: var(--text-body);
	}
	.why {
		color: var(--muted);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
		font-size: var(--text-callout);
		font-weight: var(--weight-semibold);
		color: var(--fg);
	}
	.field input {
		height: var(--size-segmented);
		padding: 0 var(--space-12);
		border: var(--size-hairline) solid var(--accent);
		border-radius: var(--radius-8);
		background: var(--surface);
		color: var(--fg);
		font: inherit;
		font-weight: var(--weight-regular);
		outline: none;
		user-select: text;
	}
	@media (prefers-reduced-motion: reduce) {
		canvas.ready,
		.pill,
		.segmented button {
			transition: none;
		}
	}
</style>
