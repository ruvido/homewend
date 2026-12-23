<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- EDB2: the editor, in the viewer's place, after Photomator for Mac: a
     toolbar, the photo drawn live by the GPU, a panel floating over it, and
     the presets in a strip under the photo. What Save keeps is drawn again
     by the engine, and a phone hears it. -->
<script lang="ts">
	import { onMount, tick, untrack } from 'svelte';
	import Dialog from './Dialog.svelte';
	import PrimaryButton from './PrimaryButton.svelte';
	import SecondaryButton from './SecondaryButton.svelte';
	import Menu, { type MenuItem } from './Menu.svelte';
	import Toolbar from './Toolbar.svelte';
	import ToolbarButton from './ToolbarButton.svelte';
	import ToolbarTitle from './ToolbarTitle.svelte';
	import Segmented from './Segmented.svelte';
	import Panel from './Panel.svelte';
	import PanelSection from './PanelSection.svelte';
	import Slider from './Slider.svelte';
	import Curves from './Curves.svelte';
	import ImageChoices from './ImageChoices.svelte';
	import { blend, px, rise, swap } from '#lib/motion.js';
	import { autoOf, getEdit, getFile, getSettings, pictureOf, putSettings, saveEdits, type GridPhoto, type Preset, type Shown } from '#lib/api.js';
	import { Developer, bent, curvesBetween, dragged, fitted, flipped, frameOf, lowest, readEdit, same, shaped, shapes, tools, turnedLeft, writeEdit, type Channel, type Edit, type Tool } from '#lib/develop.js';
	import { text } from '#lib/strings.js';
	import { kept as keptAt } from '#lib/format.js';

	let { photo, taken, onclose }: { photo: GridPhoto; taken: string; onclose: (now?: Shown) => void } = $props();

	let tab = $state<'adjust' | 'crop'>('adjust');
	// The presets' strip under the photo, shown by its toggle (⌥P).
	let strip = $state(false);
	const stripShown = $derived(strip && tab === 'adjust');
	let stripH = $state(0);
	// The panel's sections, as Photomator groups its adjustments.
	const sections = [
		{ id: 'light', tools: ['Exposure', 'Contrast', 'Highlights', 'Shadows', 'Whites', 'Blacks'] },
		{ id: 'curves', tools: [] },
		{ id: 'color', tools: ['Warmth', 'Tint', 'Vibrance', 'BlackWhite'] },
		{ id: 'effects', tools: ['Clarity', 'Sharpen', 'Vignette'] }
	] as const satisfies { id: keyof typeof text.sections; tools: Tool[] }[];
	// Every section open: the panel scrolls when the window is short.
	let opened = $state({ light: true, curves: true, color: true, effects: true });
	const tracks: Partial<Record<Tool, 'warmth' | 'vivid'>> = { Warmth: 'warmth', Vibrance: 'vivid' };

	// The edit as it stands, as it was opened, the steps Undo walks back and
	// those Redo walks forward again, each with the preset on then; a new
	// change forgets the second.
	type Step = { edit: Edit; on: On };
	let edit = $state.raw<Edit>(readEdit(null));
	let kept = $state.raw<Edit>(readEdit(null));
	let past = $state.raw<Step[]>([]);
	let future = $state.raw<Step[]>([]);
	// A slider, a frame or the strength being moved: what was there before it.
	let moving = $state.raw<Step | null>(null);
	// The turn the computer gave the photo, drawn while it has no edit.
	let turn = 0;
	let held = $state(false);
	let saving = $state(false);
	let failed = $state('');
	let ready = $state(false);

	const changed = $derived(ready && !same(edit, kept));

	// A new step: whatever preset was on, and Original, let go.
	function step(to: Edit) {
		past = [...past, { edit, on }];
		future = [];
		show({ edit: to, on: null });
	}
	// A preset deleted since is not on again.
	function show(to: Step) {
		edit = to.edit;
		on = to.on && presets.some((p) => p.id === to.on!.id) ? to.on : null;
		held = false;
	}
	// The first change of a move; one of the strength keeps the preset on.
	function begin(strength = false) {
		moving ??= { edit, on };
		held = false;
		if (!strength) on = null;
	}
	function end() {
		if (moving && !same(moving.edit, edit)) {
			past = [...past, moving];
			future = [];
		}
		moving = null;
	}
	// Not during a move: its end would put back what Undo took.
	function undo() {
		if (!past.length || moving) return;
		future = [...future, { edit, on }];
		show(past[past.length - 1]);
		past = past.slice(0, -1);
	}
	function redo() {
		if (!future.length || moving) return;
		past = [...past, { edit, on }];
		show(future[future.length - 1]);
		future = future.slice(0, -1);
	}
	function setTool(t: Tool, v: number) {
		begin();
		edit = { ...edit, adjust: { ...edit.adjust, [t]: v } };
	}
	// Tools back to zero, one step of Undo.
	const zeroed = (ts: readonly Tool[]) => ({ ...edit.adjust, ...Object.fromEntries(ts.map((t) => [t, 0])) });
	const setCount = (ts: readonly Tool[]) => ts.filter((t) => edit.adjust[t]).length;
	const zero = (ts: readonly Tool[]) => setCount(ts) && step({ ...edit, adjust: zeroed(ts) });
	const curveCount = $derived(Object.keys(bent(edit.curves) ?? {}).length);
	const straighten = () => step({ ...edit, curves: undefined });
	const zeroAll = () => step({ ...edit, adjust: zeroed(tools), curves: undefined });

	let canvas = $state<HTMLCanvasElement>();
	let stageW = $state(0);
	let stageH = $state(0);
	let dev: Developer | undefined;
	let camera = $state('');
	let bmp: ImageBitmap | undefined;
	let W = $state(0);
	let H = $state(0);
	// Closed: what was still on its way draws nothing.
	let left = false;
	onMount(() => {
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
				bmp = await createImageBitmap(blob, { colorSpaceConversion: 'none', premultiplyAlpha: 'none' });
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
		// The camera, after the file's name in the title.
		getFile(photo).then((f) => f.camera && (camera = f.camera)).catch(() => {});
		return () => {
			left = true;
			dev?.release();
			thumbDev?.then((d) => d.release()).catch(() => {});
		};
	});

	// Drawn once a frame at most, with the newest values: a fast slider skips values, never frames.
	// The original: as it came, whole; zoomed in, in this edit's frame, so the
	// part looked at stays where it is and only its look changes.
	const shown = $derived.by(() => (!held ? edit : zoomed ? { ...edit, ...lookOf(readEdit(null, turn)) } : readEdit(null, turn)));
	const cropping = $derived(tab === 'crop' && !held);
	const density = typeof devicePixelRatio === 'number' ? devicePixelRatio : 1;
	// While something moves, at most moved px a frame: the drag keeps its frames; let go, it is drawn sharp.
	// shortcut: half a million px, measured at 60 fps with every tool on an Intel HD 3000 (28/11); tune on other GPUs.
	const moved = 500_000;
	// Zoomed in: one pixel of the photo to one of the screen. Cropping
	// fits it again: the frame it was zoomed on may change there.
	let zoom = $state(false);
	$effect(() => {
		if (cropping) zoom = false;
	});
	const zoomed = $derived(zoom && !cropping);
	let fit = $state<HTMLDivElement>();
	// The frame fitted to the stage, by how much: under 1 / density, zooming in shows more.
	const fitScale = $derived.by(() => {
		if (!W || !stageW || !stageH) return 0;
		const f = frameOf(shown.crop, W, H);
		return Math.min(stageW / f.fw, stageH / f.fh);
	});
	// The canvas: the frame fitted or zoomed, or the whole stage while cropping.
	const box = $derived.by(() => {
		if (!fitScale) return { w: 0, h: 0 };
		if (cropping) return { w: stageW, h: stageH };
		const f = frameOf(shown.crop, W, H);
		const s = zoomed ? 1 / density : fitScale;
		return { w: Math.round(f.fw * s), h: Math.round(f.fh * s) };
	});
	async function zoomAt(fx: number, fy: number) {
		if (zoomed || cropping || fitScale >= 1 / density) return void (zoom = false);
		zoom = true;
		await tick();
		if (fit) [fit.scrollLeft, fit.scrollTop] = [fx * box.w - fit.clientWidth / 2, fy * box.h - fit.clientHeight / 2];
	}
	// A press held on the photo shows the original until let go, as in
	// Photomator; moved, it pans the photo zoomed in. A double click zooms.
	const HOLD_MS = 250;
	let press: { x: number; y: number; left: number; top: number; timer: number; showing: boolean; panning: boolean } | null = null;
	// When a press last showed the original: the click that ends it is no half of a double click.
	let shownAt = 0;
	function pressDown(e: PointerEvent) {
		if (cropping || e.button !== 0 || !ready || !fit) return;
		e.currentTarget instanceof Element && e.currentTarget.setPointerCapture(e.pointerId);
		const timer = window.setTimeout(() => press && !held && ((press.showing = true), (held = true)), HOLD_MS);
		press = { x: e.clientX, y: e.clientY, left: fit.scrollLeft, top: fit.scrollTop, timer, showing: false, panning: false };
	}
	function pressMove(e: PointerEvent) {
		if (!press || press.showing || !fit) return;
		const dx = e.clientX - press.x, dy = e.clientY - press.y;
		if (!press.panning && Math.hypot(dx, dy) < 4) return;
		clearTimeout(press.timer);
		press.panning = true;
		if (zoomed) [fit.scrollLeft, fit.scrollTop] = [press.left - dx, press.top - dy];
	}
	function pressUp() {
		if (!press) return;
		clearTimeout(press.timer);
		if (press.showing) (held = false), (shownAt = performance.now());
		press = null;
	}
	function doubleClick(e: MouseEvent) {
		if (performance.now() - shownAt < 600 || !(e.currentTarget instanceof Element)) return;
		const r = e.currentTarget.getBoundingClientRect();
		zoomAt((e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height);
	}
	// The photo's place moving with the strip: drawn as during a move.
	let sliding = $state(false);
	const dpr = $derived((moving || sliding) && box.w ? Math.min(density, Math.sqrt(moved / (box.w * box.h))) : density);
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
	const uncrop = () => crop(readEdit(null, turn).crop);
	const uncropped = $derived(same({ ...edit, crop: readEdit(null, turn).crop }, edit));

	// Presets: the one on, its strength, and the tools and curves before it.
	let presets = $state<Preset[]>([]);
	type On = { id: string; name: string; strength: number; before: Look } | null;
	/** What a preset sets of an edit. */
	type Look = Pick<Edit, 'adjust' | 'curves'>;
	const lookOf = ({ adjust, curves }: Look): Look => ({ adjust, curves });
	let on = $state.raw<On>(null);
	function withPreset(p: Preset, strength: number, before: Look): Edit {
		const adjust = { ...before.adjust };
		for (const t of tools) {
			const from = before.adjust[t] ?? 0;
			adjust[t] = from + Math.round(((p.adjust[t] ?? 0) - from) * strength / 100);
		}
		return { ...edit, adjust, curves: curvesBetween(before.curves, bent(p.curves), strength / 100) };
	}
	// None takes the one on off: the tools as they were before it.
	const none = '';
	function pick(id: string) {
		const before = on ? on.before : lookOf(edit);
		const p = presets.find((x) => x.id === id);
		if (!p) {
			if (on) step({ ...edit, ...before });
			return;
		}
		step(withPreset(p, 100, before));
		on = { id: p.id, name: p.name, strength: 100, before };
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
		keepPresets([...presets, { id: crypto.randomUUID(), name, adjust: Object.fromEntries(tools.map((t) => [t, edit.adjust[t] ?? 0])), curves: bent(edit.curves) }]);
	}

	// The strip's pictures: the photo under its crop with each preset on,
	// drawn by a second developer on a small copy of the photo (small) while
	// the strip shows. A preset sets every tool, so its picture changes only with
	// the crop; None's, the tools as they are, also after each move.
	let thumbs = $state.raw<Record<string, string>>({});
	let thumbDev: Promise<Developer> | undefined;
	const thumbCanvas = typeof document === 'undefined' ? undefined : document.createElement('canvas');
	/** The second developer with the photo under crop on its canvas, as big as a picture of the strip, its short side, on this screen. */
	function small(crop: Edit['crop'], draw: (d: Developer) => void) {
		if (!bmp || !thumbCanvas) return;
		const side = px('size-action') * density;
		const f = frameOf(crop, W, H);
		const s = side / Math.min(f.fw, f.fh);
		// shortcut: the copy is four pictures' worth on its short side, sharp down to a crop a quarter of the photo; size it by the crop if tighter crops matter.
		thumbDev ??= createImageBitmap(bmp, { resizeWidth: Math.ceil(W * Math.min(1, (4 * side) / Math.min(W, H))), colorSpaceConversion: 'none', premultiplyAlpha: 'none' }).then((small) => {
			const d = new Developer(thumbCanvas);
			d.setPhoto(small, W, H);
			return d;
		});
		thumbDev.then((d) => {
			if (left) return;
			thumbCanvas.width = Math.round(f.fw * s);
			thumbCanvas.height = Math.round(f.fh * s);
			draw(d);
		}, () => (thumbDev = undefined)); // Not made: made again the next time.
	}
	const drawThumbs = (crop: Edit['crop'], list: { id: string; e: Edit }[]) =>
		small(crop, (d) => {
			const drawn = list.map(({ id, e }) => (d.draw(e, false), [id, thumbCanvas!.toDataURL('image/jpeg')]));
			thumbs = { ...thumbs, ...Object.fromEntries(drawn) };
		});
	// Told apart by value: a change of the tools is no change of it.
	const cropNow = $derived(JSON.stringify(edit.crop));
	$effect(() => {
		if (!stripShown || !ready) return;
		void cropNow;
		const list = presets;
		untrack(() => drawThumbs(edit.crop, list.map((p) => ({ id: p.id, e: withPreset(p, 100, { adjust: {} }) }))));
	});
	$effect(() => {
		if (!stripShown || !ready || moving) return;
		const e = { ...edit, ...on?.before };
		untrack(() => drawThumbs(e.crop, [{ id: none, e }]));
	});
	// The histograms under the curves: of what the curves work on, so they
	// change with the crop and the tools before them, once a move is let go.
	let histograms = $state.raw<Record<Channel, number[]>>();
	const beforeCurves = $derived(JSON.stringify({ ...edit, curves: undefined }));
	$effect(() => {
		if (tab !== 'adjust' || !opened.curves || !ready || moving) return;
		void beforeCurves;
		untrack(() => small(edit.crop, (d) => (histograms = d.histograms(edit))));
	});
	let presetMenu = $state<{ anchor: Element; preset: Preset } | null>(null);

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
		const item = (label: string, e: Edit, check: boolean, detail?: string): MenuItem => ({ label, check, detail, run: () => {
			if (!same(e, edit)) step(e);
		} });
		const now = same(edit, original) || shown ? [] : [item(text.now, edit, true, text.unsaved)];
		// Two kept in one minute are told apart by their seconds.
		const minutes = versions.map((v) => keptAt(new Date(v.at)));
		const label = (v: { at: number }, i: number) => (minutes.indexOf(minutes[i]) !== minutes.lastIndexOf(minutes[i]) ? keptAt(new Date(v.at), true) : minutes[i]);
		return [...now, ...versions.map((v, i) => item(label(v, i), v.edit, v === shown)), { separator: true }, item(text.original, original, same(edit, original))];
	}
	// The crop's shapes, as a pop-up.
	let aspectAt = $state<HTMLElement | null>(null);
	const aspectItems = (): MenuItem[] => shapes.map((s) => ({ label: text.shapes[s], check: edit.crop.shape === s, run: () => crop(shaped(edit.crop, s, W, H)) }));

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
		// A dialog has the keys.
		if (naming !== null || deleting) return;
		// A menu has the keys.
		if (versionsAt || aspectAt || presetMenu) return;
		const mod = e.metaKey || e.ctrlKey;
		const k = e.key.toLowerCase();
		const typing = e.target instanceof HTMLInputElement && e.target.type === 'text';
		// Redo is ⇧⌘Z on a Mac, Ctrl+Y or Ctrl+Shift+Z elsewhere.
		const run: (() => void) | false =
			mod && (k === 'y' || (e.shiftKey && k === 'z')) ? redo
			: mod && k === 'z' ? undo
			// Auto Tone's key in Lightroom Classic.
			: mod && k === 'u' ? toggleAuto
			: mod && k === 's' ? save
			// By the key's place: ⌥P types π on a Mac.
			: e.altKey && !mod && e.code === 'KeyP' ? () => tab === 'adjust' && (strip = !strip)
			: mod || e.altKey || typing ? false
			// The before and after key of desktop editors.
			: e.key === '\\' ? () => (held = !held)
			: k === 'a' ? () => (tab = 'adjust')
			: k === 'c' ? () => (tab = 'crop')
			// The viewer's zoom key; Esc zooms out before it closes.
			: k === 'z' ? () => zoomAt(0.5, 0.5)
			: e.key === 'Escape' ? () => (zoomed ? (zoom = false) : onclose())
			: false;
		if (!run) return;
		e.preventDefault();
		run();
	}
	const degrees = (half: number) => (half > 0 ? '+' : half < 0 ? '−' : '') + Math.abs(half) / 2 + '°';
</script>

<svelte:window onkeydown={key} />

<div class="editor" data-theme="viewer" in:swap out:swap={{ leaving: true }}>
	<Toolbar>
		<ToolbarButton label={text.cancel} title={text.withKey(text.cancel, text.keys.esc)} onclick={() => onclose()} />
		<ToolbarButton icon="layout-split" label={text.original} pressed={held} title={text.withKey(text.original, text.keys.original)} onclick={() => (held = !held)} />
		<ToolbarButton variant="secondary" icon="clock-history" label={text.versions} menu open={!!versionsAt} disabled={!ready} onclick={(e) => (versionsAt = versionsAt ? null : e.currentTarget)} />
		<span class="gap"></span>
		<ToolbarTitle title={taken} detail={camera ? `${photo.name} · ${camera}` : photo.name} />
		{#if failed}<span class="failed">{failed}</span>{/if}
		<span class="grow"></span>
		<ToolbarButton icon="arrow-90deg-left" title={text.withKey(text.undo, text.keys.undo)} disabled={!past.length} onclick={undo} />
		<ToolbarButton icon="arrow-90deg-right" title={text.withKey(text.redo, text.keys.redo)} disabled={!future.length} onclick={redo} />
		<span class="gap"></span>
		<Segmented
			bind:selected={tab}
			iconOnly
			options={[
				{ value: 'adjust', label: text.adjust, icon: 'sliders', title: text.withKey(text.adjust, text.keys.adjust) },
				{ value: 'crop', label: text.crop, icon: 'crop', title: text.withKey(text.crop, text.keys.crop) }
			]}
		/>
		<ToolbarButton icon="palette" pressed={stripShown} disabled={tab !== 'adjust'} title={text.withKey(text.presets, text.keys.presets)} onclick={() => (strip = !strip)} />
		<span class="gap"></span>
		<ToolbarButton variant="primary" label={text.save} title={text.withKey(text.save, text.keys.save)} disabled={!changed || saving} onclick={save} />
	</Toolbar>
	<div class="body">
		<div class="stage" style:--strip={stripShown ? `calc(${stripH}px + var(--space-8))` : '0px'} ontransitionrun={() => (sliding = true)} ontransitionend={() => (sliding = false)} ontransitioncancel={() => (sliding = false)} role="presentation">
			<div class="fit" class:zoomed bind:this={fit} bind:clientWidth={stageW} bind:clientHeight={stageH}>
				<canvas
					bind:this={canvas}
					class:ready
					class:zoomable={!cropping && fitScale < 1 / density}
					style:width="{box.w}px"
					style:height="{box.h}px"
					onpointerdown={pressDown}
					onpointermove={pressMove}
					onpointerup={pressUp}
					onpointercancel={pressUp}
					ondblclick={doubleClick}
				></canvas>
				{#if held || nothing}<span class="note" in:swap out:swap={{ leaving: true }}>{held ? text.original : text.nothingToChange}</span>{/if}
				{#if cropRect}
					<!-- CropFrame: the thirds, the corners, and around it the photo dimmed. -->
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
							<i
								class="handle"
								class:corner={hx && hy}
								class:l={hx < 0}
								class:r={hx > 0}
								class:t={hy < 0}
								class:b={hy > 0}
								style:cursor={hx && hy ? (hx === hy ? 'nwse-resize' : 'nesw-resize') : hx ? 'ew-resize' : 'ns-resize'}
								onpointerdown={(e) => grab(e, hx, hy)}
								onpointermove={pull}
								onpointerup={letGo}
								onpointercancel={letGo}
								role="presentation"
							></i>
						{/each}
					</div>
				{/if}
			</div>
		</div>
		{#if stripShown}
			<div class="strip" bind:offsetHeight={stripH} in:rise out:rise={{ leaving: true }}>
				<ImageChoices
					items={[{ id: none, label: text.noPreset, src: thumbs[none] }, ...presets.map((p) => ({ id: p.id, label: p.name, src: thumbs[p.id] }))]}
					selected={on?.id ?? none}
					onpick={pick}
					onmenu={(e, id) => {
						const p = presets.find((x) => x.id === id);
						if (p) presetMenu = { anchor: e.currentTarget as Element, preset: p };
					}}
				/>
				<span class="grow"></span>
				<span class="save"><ToolbarButton variant="secondary" icon="plus-lg" label={text.savePresetEllipsis} disabled={!ready} onclick={() => (naming = '')} /></span>
			</div>
		{/if}
	</div>
	<Panel>
		{#key tab}
			<div in:blend>
				{#if tab === 'adjust'}
					{#each sections as s (s.id)}
						{@const n = s.id === 'curves' ? curveCount : setCount(s.tools)}
						<PanelSection title={text.sections[s.id]} bind:open={opened[s.id]} summary={n ? text.setCount(n) : undefined}>
							{#snippet actions()}
								{#if n}<ToolbarButton small icon="arrow-counterclockwise" title={text.resetIt(text.sections[s.id])} onclick={() => (s.id === 'curves' ? straighten() : zero(s.tools))} />{/if}
								{#if s.id === 'light'}<ToolbarButton small icon="magic" label={text.auto} pressed={autoOn} disabled={!ready} title={text.withKey(text.auto, text.keys.auto)} onclick={toggleAuto} />{/if}
							{/snippet}
							{#if s.id === 'curves'}
								<Curves curves={edit.curves} {histograms} disabled={!ready} oninput={(curves) => (begin(), (edit = { ...edit, curves }))} onchange={end} />
							{/if}
							{#each s.tools as t (t)}
								<Slider
									label={text.tools[t]}
									value={edit.adjust[t] ?? 0}
									min={lowest(t)}
									track={tracks[t]}
									disabled={!ready}
									oninput={(v) => setTool(t, v)}
									onchange={end}
									onreset={() => zero([t])}
								/>
							{/each}
						</PanelSection>
					{/each}
				{:else}
					<PanelSection title={text.crop} collapsible={false}>
						{#snippet actions()}
							{#if !uncropped}<ToolbarButton small icon="arrow-counterclockwise" title={text.resetIt(text.crop)} onclick={uncrop} />{/if}
						{/snippet}
						<ToolbarButton variant="secondary" icon="aspect-ratio" label={text.shapes[edit.crop.shape]} title={text.aspect} menu open={!!aspectAt} disabled={!ready} onclick={(e) => (aspectAt = aspectAt ? null : e.currentTarget)} />
						<Slider
							label={text.straighten}
							value={edit.crop.angle}
							min={-90}
							max={90}
							shown={degrees(edit.crop.angle)}
							disabled={!ready}
							oninput={(v) => (begin(), (edit = { ...edit, crop: fitted({ ...edit.crop, angle: v }, W, H) }))}
							onchange={end}
							onreset={() => crop(fitted({ ...edit.crop, angle: 0 }, W, H))}
						/>
						<div class="row">
							<ToolbarButton variant="secondary" icon="arrow-counterclockwise" label={text.rotate} disabled={!ready} onclick={() => crop(turnedLeft(edit.crop))} />
							<ToolbarButton variant="secondary" icon="symmetry-vertical" label={text.flip} disabled={!ready} onclick={() => crop(flipped(edit.crop))} />
						</div>
					</PanelSection>
				{/if}
			</div>
		{/key}
		{#snippet foot()}
			{#if tab === 'adjust'}
				{#if on}<Slider label={text.strengthOf(on.name)} value={on.strength} min={0} shown="{on.strength}%" oninput={strengthTo} onchange={end} />{/if}
				<ToolbarButton variant="secondary" label={text.reset} title={text.resetAll} disabled={!setCount(tools) && !curveCount} onclick={zeroAll} />
			{:else}
				<ToolbarButton variant="secondary" label={text.reset} title={text.resetIt(text.crop)} disabled={uncropped} onclick={uncrop} />
			{/if}
		{/snippet}
	</Panel>
	<!-- Inside, so the menus and dialogs take the editor's theme. -->
	{#if versionsAt}<Menu items={versionItems()} anchor={versionsAt} pulldown onclose={() => (versionsAt = null)} />{/if}
	{#if aspectAt}<Menu items={aspectItems()} anchor={aspectAt} pulldown onclose={() => (aspectAt = null)} />{/if}
	{#if presetMenu}
		{@const p = presetMenu.preset}
		<Menu items={[{ label: text.deleteEllipsis, danger: true, run: () => void (deleting = p) }]} anchor={presetMenu.anchor} onclose={() => (presetMenu = null)} />
	{/if}
	{#if naming !== null}
		<Dialog title={text.savePreset} oncancel={() => (naming = null)}>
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
		<Dialog title={text.deletePresetAsk(p.name)} oncancel={() => (deleting = null)}>
			<p class="why">{text.deletePresetWhy}</p>
			{#snippet actions()}
				<SecondaryButton onclick={() => (deleting = null)}>{text.cancel}</SecondaryButton>
				<PrimaryButton danger onclick={() => remove(p.id)}>{text.deleteIt}</PrimaryButton>
			{/snippet}
		</Dialog>
	{/if}
</div>

<style>
	.editor {
		position: fixed;
		inset: 0;
		z-index: 31;
		-webkit-app-region: no-drag;
		display: flex;
		flex-direction: column;
		background: var(--bg);
		color: var(--text);
		/* What the floating panel takes of the width, with its margins. */
		--beside: calc(var(--size-panel-editor) + 2 * var(--space-8));
	}
	.grow {
		flex: 1;
	}
	.gap {
		width: var(--space-8);
		flex-shrink: 0;
	}
	.editor .failed {
		font-size: var(--text-body);
		white-space: nowrap;
	}
	.body {
		flex: 1;
		min-height: 0;
		position: relative;
	}
	/* The photo's place: what the panel, and the strip when it shows, leave. */
	.stage {
		position: absolute;
		top: 0;
		left: 0;
		/* Above the strip, moving as it rises and sinks. */
		bottom: var(--strip);
		right: var(--beside);
		transition: bottom var(--motion-base) var(--ease-out);
	}
	.fit {
		position: absolute;
		inset: var(--space-24);
		display: grid;
		/* Safe: a photo zoomed in larger than the stage scrolls from its edge, not cut at it. */
		place-items: safe center;
		overflow: hidden;
	}
	.fit.zoomed {
		overflow: auto;
		scrollbar-width: none;
	}
	canvas.zoomable {
		cursor: zoom-in;
	}
	.zoomed canvas.zoomable {
		cursor: grab;
	}
	.zoomed canvas.zoomable:active {
		cursor: grabbing;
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
		padding: var(--space-6) var(--space-12);
		border-radius: var(--radius-full);
		background: var(--material);
		backdrop-filter: blur(var(--size-blur));
		color: var(--fg);
		font-size: var(--text-callout);
		line-height: var(--lh-callout);
		font-weight: var(--weight-semibold);
	}
	.frame {
		position: absolute;
		box-shadow: 0 0 0 100vmax var(--scrim);
		outline: var(--size-hairline) solid var(--on-photo);
		background:
			linear-gradient(var(--on-photo-muted), var(--on-photo-muted)) 33.33% 0 / var(--size-hairline) 100% no-repeat,
			linear-gradient(var(--on-photo-muted), var(--on-photo-muted)) 66.67% 0 / var(--size-hairline) 100% no-repeat,
			linear-gradient(var(--on-photo-muted), var(--on-photo-muted)) 0 33.33% / 100% var(--size-hairline) no-repeat,
			linear-gradient(var(--on-photo-muted), var(--on-photo-muted)) 0 66.67% / 100% var(--size-hairline) no-repeat;
		cursor: move;
		touch-action: none;
	}
	/* A side's grip, unseen, on its middle. */
	.handle {
		position: absolute;
		left: 50%;
		top: 50%;
		width: var(--space-16);
		height: var(--space-16);
		translate: -50% -50%;
	}
	.l {
		left: 0;
	}
	.r {
		left: 100%;
	}
	.t {
		top: 0;
	}
	.b {
		top: 100%;
	}
	/* A corner: a bracket over the frame's corner, as CropFrame draws it. */
	.corner {
		translate: none;
		border: 0 solid var(--on-photo);
	}
	.corner.l {
		left: calc(-1 * var(--space-2));
		border-left-width: calc(2 * var(--size-stroke));
	}
	.corner.r {
		left: auto;
		right: calc(-1 * var(--space-2));
		border-right-width: calc(2 * var(--size-stroke));
	}
	.corner.t {
		top: calc(-1 * var(--space-2));
		border-top-width: calc(2 * var(--size-stroke));
	}
	.corner.b {
		top: auto;
		bottom: calc(-1 * var(--space-2));
		border-bottom-width: calc(2 * var(--size-stroke));
	}
	/* The presets' strip, along the bottom of the photo's place, on the panel's material. */
	.strip {
		position: absolute;
		left: var(--space-8);
		bottom: var(--space-8);
		right: calc(var(--beside) + var(--space-8));
		padding: var(--space-8);
		display: flex;
		align-items: flex-start;
		gap: var(--space-8);
		background: var(--material);
		backdrop-filter: blur(var(--size-blur));
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-12);
	}
	.save {
		align-self: center;
	}
	.row {
		display: flex;
		gap: var(--space-8);
	}
	.why {
		color: var(--muted);
		font-size: var(--text-body);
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
		.stage,
		canvas.ready {
			transition: none;
		}
	}
</style>
