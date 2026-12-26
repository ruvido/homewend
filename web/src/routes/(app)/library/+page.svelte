<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { tick, untrack } from 'svelte';
	import { app, refresh } from '#lib/app.svelte.js';
	import { convertNegatives, copiesOf, getImports, getPhotos, undoEdits, holds, idOf, isNegative, makeCopies, mark, patched, photosIn, turn, type GridPhoto, type ImportRecord, type MarkAct, type PhotoKey, type Shown, type Undo } from '#lib/api.js';
	import { isView } from '#lib/library.js';
	import Dialog from '#lib/components/Dialog.svelte';
	import { folderPlace, importPlace, placeOf, urlOf } from '#lib/places.js';
	import { nameOf } from '#lib/imports.js';
	import ToolbarButton from '#lib/components/ToolbarButton.svelte';
	import { text } from '#lib/strings.js';
	import Grid from '#lib/components/Grid.svelte';
	import EmptyLibrary from '#lib/screens/EmptyLibrary.svelte';
	import Viewer from '#lib/components/Viewer.svelte';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import TakeOut from '#lib/components/TakeOut.svelte';
	import EmptyTrash from '#lib/components/EmptyTrash.svelte';
	import GiveDate from '#lib/components/GiveDate.svelte';
	import ApplyPreset from '#lib/components/ApplyPreset.svelte';
	import SecondaryButton from '#lib/components/SecondaryButton.svelte';
	import LibraryFilter from '#lib/components/LibraryFilter.svelte';
	import { finder } from '#lib/finder.svelte.js';
	import { badgesOf, countBadges, isFiltering, noFilter, search } from '#lib/filter.js';
	import { copyPhotos, deleteKey, isDelete, photoItems } from '#lib/photos.js';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import AlbumMenu from '#lib/components/AlbumMenu.svelte';
	import { addTo, albumActions, albums, makeCover, removeFrom, rename } from '#lib/albums.svelte.js';
	import { folderActions, phoneFolder } from '#lib/folders.js';
	import type { IconName } from '#lib/icons.js';
	import { ms, swap } from '#lib/motion.js';
	import { day, localNow } from '#lib/format.js';

	let open = $state<number | null>(null);
	// The viewer opened by a tile's menu on its Info, or its editor.
	let info = $state(false);
	let editing = $state(false);

	const place = $derived(placeOf(page.url));
	// The place's photos, and those the search keeps of them: the grid, the
	// viewer and the selection know only these.
	// Raw: a hundred thousand photos are replaced whole, never each watched.
	let list = $state.raw<GridPhoto[]>([]);
	let loaded = $state(false);
	const filter = $derived(finder.filter);
	// Counted once the list is whole.
	const counts = $derived(loaded ? countBadges(list) : {});
	const badges = $derived(badgesOf(counts, filter.badges));
	// PF3: each library's owner shown, with two or more; one picked stays.
	const people = $derived.by(() => {
		const shown = (app.overview?.profiles ?? []).filter((p) => !app.settings.hidden?.includes(p));
		return shown.length < 2 ? [] : shown.filter((p) => counts['@' + p] || filter.people.includes(p)).map((p) => ({ id: p, label: p, count: counts['@' + p] ?? 0 }));
	});
	// The badges are counted only for a search: a list loaded is not walked again for none.
	const photos = $derived(search(list, filter, isFiltering(filter) ? badges : []));
	const dated = $derived(!(place.kind === 'year' && place.label === text.noDate));
	// Every person unchecked shows nothing, as the checkboxes say: not an empty library.
	const nobody = $derived(!!app.overview?.profiles.length && app.overview.profiles.every((p) => app.settings.hidden?.includes(p)));
	const empty = $derived(!app.overview || app.overview.gone || (!nobody && app.overview.total + app.overview.archived + app.overview.trashed === 0));
	// The photos not on the disk are all taken out, or none: no search there.
	$effect(() => {
		finder.offered = !empty && place.kind !== 'missing';
		return () => (finder.offered = false);
	});
	// The first and the last day; with none, today by this computer's clock.
	function bounds() {
		const today = localNow();
		const at = (p?: GridPhoto) => (p?.taken ?? today).slice(0, 10);
		return { start: at(list.findLast((p) => p.taken)), end: at(list.find((p) => p.taken)) };
	}
	// Named as the sidebar names it: a rename on a phone shows here too.
	const albumId = $derived(place.kind === 'album' ? place.id : '');
	// A phone's folder (PF2): named as the sidebar names it, its one option in the ⋯.
	const folder = $derived(place.kind === 'folder' ? phoneFolder(place.phone, place.id) : undefined);
	// Counts the folder shown hidden or shown again, not a page changed: its
	// line cross-fades on those alone.
	const line = { at: '', hidden: false, flips: 0 };
	const flips = $derived.by(() => {
		// A folder hidden or shown; IM2's import once read, its date and source.
		const at = place.kind === 'folder' && folder ? `${place.phone}/${place.id}` : place.kind === 'import' ? `import:${place.id}` : '';
		const state = place.kind === 'import' ? !!shownImport : !!folder?.hidden;
		if (at && at === line.at && state !== line.hidden) line.flips++;
		[line.at, line.hidden] = [at, state];
		return line.flips;
	});
	const inAlbum = $derived(!!albumId);
	const emptyAlbum = $derived(inAlbum && loaded && list.length === 0);
	// Add photos from an empty album (AL1b) holds while the photos are picked in All photos.
	$effect(() => {
		if (place.kind !== 'all') untrack(() => (albums.aimed = ''));
	});
	// A name asked from the viewer (New album…) is typed in the sidebar: the viewer goes.
	$effect(() => {
		if (albums.naming) untrack(() => (open = null));
	});
	// IM2: the import shown, as the engine keeps it, and its name.
	let shownImport = $state<{ record: ImportRecord; name: string } | null>(null);
	$effect(() => {
		const id = place.kind === 'import' ? place.id : '';
		shownImport = null;
		if (!id) return;
		let gone = false;
		getImports().then(async (l) => {
			const record = l.find((r) => r.id === id);
			if (gone) return;
			// One the library no longer keeps: its list, not an empty page.
			if (!record) return goto(urlOf({ kind: 'imports' }), { replaceState: true });
			const name = await nameOf(record);
			if (!gone) shownImport = { record, name };
		}, () => {});
		return () => (gone = true);
	});
	const back = () => goto(urlOf({ kind: 'imports' }));
	const title = $derived(
		place.kind === 'import'
			? (shownImport?.name ?? '')
			: place.kind === 'year'
			? place.label
			: place.kind === 'album'
				? (app.overview?.albums.find((al) => al.id === albumId)?.name ?? '')
				: place.kind === 'folder'
					? (folder?.name ?? '')
				: place.kind === 'missing'
					? loaded ? text.missingTitle(list.length) : text.notOnDisk
					: place.kind === 'archive'
						? text.archive
						: place.kind === 'trash'
							? text.trash
							: place.kind === 'favorites'
								? text.favorites
								: place.kind === 'videos'
									? text.videos
									: text.allPhotos
	);
	let takingOut = $state(false);
	// The photos the Trash showed as Empty was asked: one put in it meanwhile is not deleted.
	let emptying = $state.raw<PhotoKey[] | null>(null);
	let reload = $state(0);
	// The people hidden: another of them is another list, as a reload is.
	const hidden = $derived((app.settings.hidden ?? []).join('/'));

	// The photos picked (K1), by id; the last one picked, for Shift.
	let selected = $state(new Set<string>());
	let anchor = -1;
	// The photos being given a date: those picked, or the tile right-clicked.
	let dating = $state.raw<GridPhoto[] | null>(null);
	// ED9: a preset on the photos picked, and what they were, for Undo.
	let presetting = $state.raw<GridPhoto[] | null>(null);
	let applied = $state<{ line: string; undo: Undo } | null>(null);
	// Offered for the photos it was done to, while they are the ones picked.
	$effect(() => {
		void selected;
		untrack(() => (applied = null));
	});
	async function undoPreset(u: Undo) {
		applied = null;
		try {
			const shown = await undoEdits(u);
			turned(new Map((u.photos ?? []).map((p, i) => [idOf(p), shown[i]])));
		} catch {
			markFailed = text.notSaved;
		}
	}
	// A photo given a date in the viewer: it is opened again where the list,
	// loaded again, now has it.
	let reopen: string | null = null;
	// Another page or search, or the list loaded again: nothing picked.
	$effect(() => {
		void place;
		void reload;
		void hidden;
		void filter;
		selected = new Set();
		anchor = -1;
		markFailed = '';
	});
	// Another photo in the viewer: what failed was the last one's.
	$effect(() => {
		void open;
		markFailed = '';
	});
	// The viewer closed: the keyboard is on the photo seen last, as in Photos and Lightroom.
	let seen: string | undefined;
	$effect(() => {
		if (open !== null) seen = untrack(() => photos[open!]?.id);
		else if (seen) {
			const id = seen;
			seen = undefined;
			tick().then(() => document.querySelector<HTMLElement>(`.tile[data-id="${CSS.escape(id)}"]`)?.focus({ preventScroll: true }));
		}
	});
	function select(i: number, range: boolean) {
		const next = new Set(selected);
		if (range && anchor >= 0) {
			for (let k = Math.min(anchor, i); k <= Math.max(anchor, i); k++) next.add(photos[k].id);
		} else if (!next.delete(photos[i].id)) next.add(photos[i].id);
		anchor = i;
		selected = next;
	}
	const picked = $derived(photos.filter((p) => selected.has(p.id)));
	// What the bar acts on: a tile of two people is both their copies.
	const pickedCopies = $derived(copiesOf(picked));
	async function turnAll(ps: GridPhoto[], right: boolean) {
		// Shown a few times a second: each showing lays the whole grid out.
		const turns = new Map<string, Shown>();
		let shownAt = 0;
		try {
			for (const p of ps) {
				turns.set(p.id, await turn(p, right));
				if (performance.now() - shownAt < 200) continue;
				turned(turns);
				shownAt = performance.now();
			}
		} finally {
			turned(turns);
		}
	}
	// Convert negative: offered when every photo picked is a negative it prints; Show as
	// negative when every one is printed already. Each tile turns as its
	// print is made, the library moved under the page.
	const negatives = $derived(pickedCopies.length > 0 && pickedCopies.every(isNegative));
	const printedAll = $derived(pickedCopies.every((p) => p.positive));
	const converting = $derived(pickedCopies.some((p) => app.developing.now.includes(p.hash)));
	async function convertPicked() {
		markFailed = '';
		try {
			await convertNegatives(pickedCopies, !printedAll);
		} catch {
			markFailed = text.markFailed;
		}
	}
	// Make a copy (canvas CP2-CP4): a second edit of each file, beside it; the
	// viewer goes to the copy just made.
	// One a tile: a photo two people have is copied in the first one's library.
	const copyable = $derived(picked.filter((p) => !p.video));
	async function copy(of: GridPhoto[], open: boolean) {
		markFailed = '';
		try {
			const { copies } = await makeCopies(of);
			if (open && copies[0]) reopen = idOf(copies[0]);
		} catch {
			markFailed = text.markFailed;
			return;
		}
		reload++;
	}
	const turned = (turns: Map<string, Shown>) => (list = patched(list, (p) => (turns.has(p.id) ? { ...p, edit: undefined, ...turns.get(p.id) } : p)));
	// A heart shows at once, and is taken back if it could not be kept. One
	// after another: two quick clicks end as the last.
	let hearts: Promise<unknown> = Promise.resolve();
	function favorite(given: GridPhoto[], on: boolean) {
		const ids = new Set(given.map((p) => p.id));
		const show = (favorite: boolean) => (list = patched(list, (p) => (ids.has(p.id) ? { ...p, favorite } : p)));
		const shown = () => open !== null && given.some((p) => holds(photos[open!], p.id));
		markFailed = '';
		show(on);
		hearts = hearts
			.then(() => mark(given, 'favorite', on))
			.then(() => {
				// Its heart off, it leaves the Favorites, as one unarchived the Archive.
				if (on || place.kind !== 'favorites') return;
				if (shown()) open = null;
				reload++;
			})
			.catch(() => {
				show(!on);
				if (shown()) markFailed = text.markFailed;
			});
	}
	// Archive and Delete (Q1, Q6), Unarchive for photos all archived (Q4,
	// and in an album); in the Trash, Restore (Q5). The photos not on the
	// disk have none. Rotate and Change date… are not offered in the
	// Archive and the Trash, in the bar and the viewer alike.
	const archive: MarkAct = { icon: 'archive', label: text.archive, state: 'archived', on: true };
	const unarchive: MarkAct = { icon: 'archive', label: text.unarchive, state: 'archived', on: false };
	const del: MarkAct = { icon: 'trash', label: text.deleteIt, state: 'trashed', on: true, ask: true };
	const restore: MarkAct = { icon: 'arrow-counterclockwise', label: text.restore, state: 'trashed', on: false };
	const actsOf = (ps: GridPhoto[]) =>
		place.kind === 'trash' ? [restore] : place.kind === 'missing' ? [] : [ps.every((p) => p.archived) ? unarchive : archive, del];
	const editable = $derived(place.kind !== 'archive' && place.kind !== 'trash');
	// A tile's menu, or the selection's (GV3, GV4): what the bar and the viewer do.
	function menuOf(tiles: GridPhoto[]) {
		// A photo not on the disk has only its folder here, Take out in the viewer.
		if (tiles.some((p) => p.missing)) return photoItems(tiles, {});
		const all = copiesOf(tiles);
		// Found when chosen: the list may have come again meanwhile.
		const view = (then: () => void) => () => {
			const at = photos.findIndex((p) => p.id === tiles[0].id);
			if (at >= 0) ((open = at), then());
		};
		return photoItems(tiles, {
			info: view(() => (info = true)),
			favorite: editable ? (on) => favorite(all, on) : undefined,
			album: editable && fill ? () => pickAlbum(all, fill!, point) : undefined,
			remove: inAlbum ? () => removePicked(all) : undefined,
			cover: inAlbum ? () => coverOf(all) : undefined,
			edit: editable ? view(() => (editing = true)) : undefined,
			rotate: editable ? () => turnAll(all, false) : undefined,
			makeCopy: editable ? () => copy(tiles, false) : undefined,
			date: editable ? () => (dating = all) : undefined,
			acts: actsOf(all),
			act: (a) => act(a, all)
		});
	}
	// Copies taken out of this album: they fade, then leave the list and the
	// grid closes up (AL4b); a tile of two people keeps the other's copy, as
	// what is done in the viewer is done to the copy shown (W3). leaving: the
	// copies, for the viewer; fading: the tiles left with none, for the grid.
	// What it gives back puts them where they were at once, for Undo; the
	// engine's list, read again, follows.
	let leaving = $state(new Set<string>());
	let fading = $state(new Set<string>());
	function gone(copies: PhotoKey[]) {
		const ids = new Set(copies.map(idOf));
		const was = list;
		const here = shown;
		const without = (s: Set<string>, out: Set<string>) => new Set([...s].filter((id) => !out.has(id)));
		const tiles = new Set(list.filter((t) => copiesOf([t]).every((c) => ids.has(c.id))).map((t) => t.id));
		leaving = new Set([...leaving, ...ids]);
		fading = new Set([...fading, ...tiles]);
		const out = setTimeout(() => {
			list = list.flatMap((t) => {
				const left = copiesOf([t]).filter((c) => !ids.has(c.id));
				if (!t.copies || left.length === t.copies.length) return left.length ? [t] : [];
				return left.length > 1 ? [{ ...left[0], copies: left }] : left;
			});
			leaving = without(leaving, ids);
			fading = without(fading, tiles);
			selected = new Set();
			// The viewer on the last of them: on the one before, or closed.
			if (open !== null && open >= photos.length) open = photos.length ? photos.length - 1 : null;
		}, ms('motion-fast'));
		return () => {
			// Another page by now: the engine's list of this one is enough.
			if (shown !== here) return;
			clearTimeout(out);
			leaving = without(leaving, ids);
			fading = without(fading, tiles);
			list = was;
		};
	}
	async function coverOf(copies: PhotoKey[]) {
		markFailed = '';
		try {
			await makeCover(albumId, copies);
		} catch {
			markFailed = text.markFailed;
		}
	}
	async function removePicked(copies: PhotoKey[]) {
		markFailed = '';
		try {
			await removeFrom(albumId, copies, () => gone(copies));
		} catch {
			markFailed = text.markFailed;
		}
	}
	// Add to album: its menu, under the button or at the pointer; aimed from
	// an empty album, they go there at once and it opens.
	function pickAlbum(photos: PhotoKey[], anchor: HTMLElement, at?: { x: number; y: number }) {
		const id = albums.aimed;
		if (!id) return void (albums.picking = { anchor, at, photos, here: albumId });
		albums.aimed = '';
		addTo(id, photos).then(() => goto(urlOf({ kind: 'album', id })), () => (markFailed = text.markFailed));
	}
	const movePicked = (anchor: HTMLElement) => (albums.picking = { anchor, photos: pickedCopies, here: albumId, from: albumId, done: gone });
	// Where the last right-click was: Add to album's menu opens there.
	let fill = $state<HTMLElement>();
	let point = { x: 0, y: 0 };
	// The selection's own tools: buttons in its bar, under More in an album (AL4b).
	type Tool = { icon: IconName; label: string; title?: string; disabled?: boolean; run: () => void };
	const tools = $derived<Tool[]>(
		editable
			? [
					{ icon: 'arrow-counterclockwise', label: text.rotateLeft, title: text.withKey(text.rotateLeft, text.keys.rotateLeft), run: () => turnAll(pickedCopies, false) },
					{ icon: 'arrow-clockwise', label: text.rotateRight, title: text.withKey(text.rotateRight, text.keys.rotateRight), run: () => turnAll(pickedCopies, true) },
					{ icon: 'calendar', label: text.changeDateEllipsis, run: () => (dating = pickedCopies) },
					{ icon: 'palette', label: text.applyPreset, run: () => (presetting = pickedCopies) },
					...(copyable.length > 0 ? [{ icon: 'copy', label: text.makeCopy, run: () => copy(copyable, false) } as Tool] : []),
					...(negatives ? [{ icon: 'circle-half', label: printedAll ? text.showAsNegative : text.convertNegative, disabled: converting, run: convertPicked } as Tool] : [])
				]
			: []
	);
	let more = $state<HTMLElement | null>(null);
	const moreItems = $derived<MenuItem[]>([
		...tools.map(({ icon, label, disabled, run }) => ({ icon, label, disabled, run })),
		...actsOf(pickedCopies)
			.filter((a) => !isDelete(a))
			.map((a) => ({ icon: a.icon, label: a.label, run: () => act(a, pickedCopies) }))
	]);
	// The album's ⋯ after its name (AL4).
	let head = $state<HTMLElement | null>(null);
	// A photo archived, deleted or back leaves this list (an album and
	// the Favorites keep the archived): the list is loaded again, the viewer closed.
	let asking = $state.raw<{ act: MarkAct; photos: GridPhoto[] } | null>(null);
	let markFailed = $state('');
	async function act(a: MarkAct, on: GridPhoto[]) {
		if (a.ask && !asking) return void (asking = { act: a, photos: on });
		markFailed = '';
		try {
			await mark(on, a.state, a.on);
		} catch {
			markFailed = text.markFailed;
			return;
		}
		asking = null;
		open = null;
		reload++;
		await refresh();
	}
	// Esc lets the photos go, else closes the search; the viewer and the dialogs have their own.
	// Ctrl+A or ⌘A picks all the photos shown, Ctrl+F or ⌘F searches them;
	// Ctrl+[ and Ctrl+] (⌘ on a Mac) turn the ones picked, as in Lightroom;
	// Delete or ⌫ (⌘⌫ too, as in Photos) asks to delete them.
	function key(e: KeyboardEvent) {
		// A dialog or a menu of another part of the window (Rename, whose photos) takes the keys too.
		const free = open === null && place.kind !== 'missing' && !document.querySelector('[role=dialog],[role=menu]');
		const ctrl = e.ctrlKey || e.metaKey;
		if (e.key.toLowerCase() === 'f' && ctrl && free && finder.offered) {
			e.preventDefault();
			return finder.show();
		}
		if (e.key.toLowerCase() === 'a' && ctrl && free && !(e.target instanceof HTMLInputElement)) {
			e.preventDefault();
			selected = new Set(photos.map((p) => p.id));
			return;
		}
		if ((e.code === 'BracketLeft' || e.code === 'BracketRight') && ctrl && free && selected.size > 0 && editable) {
			e.preventDefault();
			return turnAll(pickedCopies, e.code === 'BracketRight');
		}
		if (e.key.toLowerCase() === 'c' && ctrl && free && selected.size > 0 && window.shell && !picked.some((p) => p.missing) && !getSelection()?.toString() && !(e.target instanceof HTMLInputElement)) {
			e.preventDefault();
			return copyPhotos(picked);
		}
		const typing = e.target instanceof HTMLInputElement;
		// In an album, Delete or ⌫ alone takes the photos out of it, at once (AL4b); ⌘⌫ still deletes.
		if ((e.key === 'Delete' || e.key === 'Backspace') && !ctrl && free && selected.size > 0 && !typing && inAlbum) {
			e.preventDefault();
			return removePicked(pickedCopies);
		}
		if ((e.key === 'Delete' || e.key === 'Backspace') && free && selected.size > 0 && !typing && actsOf(pickedCopies).includes(del)) {
			e.preventDefault();
			return act(del, pickedCopies);
		}
		const adder = document.querySelector<HTMLElement>('.selbar [data-album]');
		if (e.key === 'A' && e.shiftKey && !ctrl && free && !typing && adder) {
			e.preventDefault();
			return pickAlbum(pickedCopies, adder);
		}
		if (e.key === 'F2' && free && !typing && inAlbum && !e.defaultPrevented) {
			e.preventDefault();
			return rename(albumId);
		}
		// A menu open takes its own Esc.
		if (e.key !== 'Escape' || e.defaultPrevented || (e.target as Element).closest?.('[role=menu]')) return;
		if (open !== null) return;
		if (finder.open && (selected.size === 0 || e.target === finder.input)) finder.close();
		else if (selected.size > 0) selected = new Set();
		// IM2: nothing else to let go, Esc goes back to Imports.
		else if (place.kind === 'import') back();
	}


	// What the download says of this page: all here, missing, or arriving.
	const where = $derived.by(() => {
		const years = Object.values(app.jobs).flatMap((j) => j.years.map((y) => ({ ...y, running: j.running, finished: j.finished })));
		const mine =
			place.kind === 'year'
				? years.filter((y) => y.year === (place.label === text.noDate ? '' : place.label))
				: place.kind === 'all'
					? years
					: [];
		if (mine.length === 0) return null;
		const arrived = mine.reduce((n, y) => n + y.arrived, 0);
		const of = mine.reduce((n, y) => n + y.of, 0);
		if (arrived >= of) return { kind: 'ok', label: text.allHere };
		if (mine.some((y) => y.running)) return { kind: 'arriving', label: text.arriving };
		if (mine.some((y) => y.finished)) return { kind: 'missing', label: text.missing((of - arrived).toLocaleString('en')) };
		return null;
	});
	// What the page holds: how many photos and how many videos (L1); whose
	// they are is the sidebar's. The photos with no date say why they have none.
	const subtitle = $derived.by(() => {
		const n = photos.length.toLocaleString('en');
		if (loaded && photos.length === 0 && (isFiltering(filter) || nobody)) return text.searchNone;
		if (place.kind === 'missing') return text.missingDetail;
		if (place.kind === 'archive') return text.archiveSub(photos.length);
		if (place.kind === 'trash') return text.trashSub(photos.length);
		if (place.kind === 'year' && place.label === text.noDate) return text.noDateSub(n);
		const videos = photos.filter((p) => p.video).length;
		const both = text.photosAndVideos(photos.length - videos, videos);
		// PF2: whose phone it is on and, hidden, that it is a state.
		if (folder) return [...(folder.hidden ? [text.hiddenFromAllPhotos] : []), folder.phoneName, both].join(' · ');
		// IM2: when and where from, then what of it the library shows.
		if (shownImport) {
			const r = shownImport.record;
			const from =
				r.kind === 'takeout' && !r.name ? r.source.replace(/^google\//, '') || text.importFrom.takeout : r.kind === 'card' ? text.importFrom.card : r.source;
			return [text.importedFrom(day(new Date(r.at)), from), both].join(' · ');
		}
		return both;
	});

	// The library changed under the page (a phone's backup, a download): the
	// list is read again where it is, nothing picked let go, the viewer kept
	// on its photo. One change during a reading is read after it.
	// While it changes without pause (an import), reading rests REST times as
	// long as it took: a library takes no more than a fifth of the machine.
	const REST = 4;
	let restUntil = 0;
	let resting = false;
	let live = $state(0);
	let reading = false;
	let stale = false;
	let first = true;
	$effect(() => {
		void app.libraryMoved;
		if (first) return void (first = false);
		untrack(moved);
	});
	function moved() {
		if (reading) stale = true;
		else if (!resting) {
			resting = true;
			setTimeout(() => {
				resting = false;
				if (reading) stale = true;
				else live++;
			}, Math.max(0, restUntil - performance.now()));
		}
	}

	// The first photos, a screen and more, show while the whole list arrives:
	// the grid needs every photo's month to lay itself out.
	const FIRST = 500;
	// The place whose photos are shown, to tell a new place from a reload.
	let shown = '';
	let shownHidden = '';
	$effect(() => {
		const p = place;
		void reload;
		void hidden;
		void live;
		let stopped = false;
		// Another place starts empty, at its top: its title over the last
		// place's photos would say a count, a take-out, a photo not its own.
		// The same place loaded again keeps its photos until all have come:
		// the first alone would shorten the grid under the finger.
		const here = urlOf(p);
		// So is it with a person shown or hidden, but its first photos come at
		// once, in the place of the last people's: all of them take seconds.
		const again = here === shown && hidden === shownHidden;
		if (!again) ((shownHidden = hidden), (loaded = false));
		if (here !== shown) ((list = []), (finder.open = false), (finder.filter = { ...noFilter }), (shown = here));
		reading = true;
		(async () => {
			const q =
				p.kind === 'year'
					? p.label === text.noDate
						? { noDate: true }
						: { year: p.label }
					: p.kind === 'album'
						? { album: p.id }
						: p.kind === 'folder'
							? { album: folderPlace(p.phone, p.id) }
						: p.kind === 'import'
							? { album: importPlace(p.id) }
						: isView(p.kind)
							? { view: p.kind }
							: {};
			try {
				const began = performance.now();
				let got: GridPhoto[] | undefined;
				// A view's photos are few, and read by no index: whole at once.
				if (!again && !isView(p.kind)) {
					const start = await getPhotos({ ...q, limit: FIRST });
					if (stopped) return;
					list = start;
					// The limit is of copies: two people's photo is one tile of two.
					if (copiesOf(start).length < FIRST) got = start;
				}
				got ??= await getPhotos(q);
				if (stopped) return;
				const now = performance.now();
				restUntil = now + REST * (now - began);
				// The photo in the viewer, found again in the new list.
				const viewing = open !== null ? photos[open]?.id : undefined;
				list = got;
				if (viewing && !reopen) reopen = viewing;
			} catch {
				// No answer: nothing shown is better than another list.
				if (stopped) return;
				list = [];
				reading = false;
				if (stale) ((stale = false), moved());
				return;
			}
			loaded = true;
			reading = false;
			if (stale) ((stale = false), moved());
			if (reopen) {
				const i = photos.findIndex((x) => holds(x, reopen!));
				open = i >= 0 ? i : null;
				reopen = null;
			}
			// None left not on the disk, all taken out or back: the library.
			if (p.kind === 'missing' && list.length === 0) goto(urlOf({ kind: 'all' }));
		})();
		return () => (stopped = true);
	});
</script>

{#if app.overview?.gone}
	<!-- The strip under the titlebar says it (G4); there is nothing to show. -->
{:else if app.overview && empty}
	<EmptyLibrary />
{:else}
	<!-- The bar over the grid, the grid in what is left. -->
	<div class="lib">
	{#if finder.open && (dated || people.length + badges.length > 0)}
		<LibraryFilter bind:filter={finder.filter} {people} {badges} {bounds} {dated} />
	{/if}
	{#if selected.size > 0}
		<div class="selbar">
			<button class="icon" aria-label={text.clearSelection} title={text.withKey(text.clearSelection, text.keys.esc)} onclick={() => (selected = new Set())}><Icon name="x-lg" size={20} /></button>
			<b>{text.selected(selected.size)}{#if inAlbum}<small>{text.inAlbum(title)}</small>{/if}</b>
			{#if applied}
				{@const a = applied}
				<span>{a.line}</span>
				<SecondaryButton small onclick={() => undoPreset(a.undo)}>{text.undo}</SecondaryButton>
			{/if}
			{#if markFailed && !asking}<span class="failed">{markFailed}</span>{/if}
			{#if editable}
				<!-- AL2, AL4b: the albums first; in an album the rest under More, Delete last. -->
				{#if inAlbum}
					<SecondaryButton small title={text.withKey(text.removeFromAlbum, text.keys.del)} onclick={() => removePicked(pickedCopies)}><Icon name="folder-minus" size={14} />{text.removeFromAlbum}</SecondaryButton>
					<SecondaryButton small aria-haspopup="menu" onclick={(e) => movePicked(e.currentTarget)}><Icon name="box-arrow-in-right" size={14} />{text.moveToAlbum}</SecondaryButton>
				{/if}
				<SecondaryButton small data-album aria-haspopup="menu" title={text.withKey(text.addToAlbum, text.keys.addToAlbum)} onclick={(e) => pickAlbum(pickedCopies, e.currentTarget)}><Icon name="bookmark-plus" size={14} />{text.addToAlbum}</SecondaryButton>
				{#if inAlbum}
					<SecondaryButton small aria-haspopup="menu" aria-label={text.moreActions} title={text.moreActions} onclick={(e) => (more = e.currentTarget)}><Icon name="three-dots" size={14} /></SecondaryButton>
					<i class="sep"></i>
				{:else}
					{#each tools as t (t.label)}
						<SecondaryButton small title={t.title} disabled={t.disabled} onclick={t.run}><Icon name={t.icon} size={14} />{t.label}</SecondaryButton>
					{/each}
				{/if}
			{/if}
			{#each actsOf(pickedCopies).filter((a) => !inAlbum || !editable || isDelete(a)) as a (a.label)}
				<SecondaryButton small title={a === del ? text.withKey(a.label, deleteKey(inAlbum)) : undefined} onclick={() => act(a, pickedCopies)}><Icon name={a.icon} size={14} />{a.label}</SecondaryButton>
			{/each}
		</div>
	{/if}
	<!-- Under the viewer, out of reach of the keys; once closed, the photo seen last has them. -->
	<div class="fill" inert={open !== null} bind:this={fill} oncontextmenucapture={(e) => (point = { x: e.clientX, y: e.clientY })}>
	{#snippet header()}
			<div class="head" class:back={place.kind === 'import'}>
				{#if place.kind === 'import'}<span in:swap><ToolbarButton variant="secondary" icon="chevron-left" title={text.withKey(text.imports, text.keys.esc)} onclick={back} /></span>{/if}
				<div class="words">
					<div class="top">
						<!-- IM2's name comes once its import is read: it fades in, not snaps. -->
						<h1>{#if place.kind === 'import'}{#key title}<span in:swap>{title}</span>{/key}{:else}{title}{/if}</h1>
						{#if inAlbum || folder}
							{@const what = folder ? text.folder : text.album}
							<button class="icon" class:open={!!head} aria-haspopup="menu" aria-label={what} title={what} onclick={(e) => (head = e.currentTarget)}><Icon name="three-dots" size={16} /></button>
							<span class="push"></span>
						{/if}
						{#if place.kind === 'trash' && loaded && photos.length > 0}
							<PrimaryButton danger onclick={() => (emptying = copiesOf(photos))}><Icon name="trash" size={16} />{text.emptyTrash}</PrimaryButton>
						{/if}
					</div>
					<p aria-live={loaded ? 'polite' : 'off'} hidden={emptyAlbum}>
						<!-- The whole line cross-fades: nothing after it jumps as its width changes. -->
						<span class="stack">{#key flips}<span in:swap out:swap={{ leaving: true }}>
							{subtitle}{loaded ? '' : '…'}
							{#if where}
								<span class="state {where.kind}">
									·
									{#if where.kind === 'ok'}<Icon name="check-circle" size={14} />{:else if where.kind === 'missing'}<Icon name="exclamation-circle" size={14} />{:else}<Icon name="hourglass-split" size={14} />{/if}
									{where.label}
								</span>
							{/if}
						</span>{/key}</span>
					</p>
					{#if place.kind === 'missing' && list.length > 0}
						<div class="out">
							<PrimaryButton onclick={() => (takingOut = true)}>{text.takeOutAll}</PrimaryButton>
							<span>{text.takeOutNote}</span>
						</div>
					{/if}
				</div>
			</div>
	{/snippet}
	{#if emptyAlbum}
		<!-- AL1b: an album with nothing in it yet; Add photos picks them in All photos. -->
		<div class="empty">
			{@render header()}
			<div class="none" in:swap>
				<b>{text.emptyAlbum}</b>
				<SecondaryButton onclick={() => ((albums.aimed = albumId), goto(urlOf({ kind: 'all' })))}><Icon name="plus-lg" size={16} />{text.addPhotos}</SecondaryButton>
			</div>
		</div>
	{:else}
		<Grid {photos} withYear={place.kind !== 'year'} onopen={(i) => (open = i)} {selected} onselect={select} view={filter} settled={loaded} menu={menuOf} leaving={fading} {header} />
	{/if}
	</div>
	</div>
	<AlbumMenu />
	{#if more}<Menu items={moreItems} anchor={more} pulldown grow onclose={() => (more = null)} />{/if}
	{#if head}<Menu items={place.kind === 'folder' ? folderActions(place.phone, place.id) : albumActions(albumId)} anchor={head} pulldown grow onclose={() => (head = null)} />{/if}
	<Viewer {photos} bind:index={open} bind:info bind:editing {actsOf} {editable} held={asking !== null} failed={markFailed} onact={(a, p) => act(a, [p])} onturned={(id, now) => turned(new Map([[id, now]]))} onfavorite={editable ? (p, on) => favorite([p], on) : undefined} ontakenout={() => reload++} ondated={(id) => ((reopen = id), (open = null), reload++)} oncopy={editable ? (p) => copy([p], true) : undefined} onalbum={editable ? (p, anchor, at) => pickAlbum([p], anchor, at) : undefined} onremove={inAlbum ? (p) => removePicked([p]) : undefined} oncover={inAlbum ? (p) => coverOf(copiesOf([p])) : undefined} {leaving} />
	{#if asking}
		<!-- Q2: Delete asks first; the photos go to the Trash, never off the disk,
		     counted as the grid shows them: each shown person's copy goes. -->
		<!-- A copy is deleted alone, for good (CP5); with photos, they go to the Trash. -->
		{@const files = asking.photos.filter((p) => !p.copy)}
		{@const copies = asking.photos.length - files.length}
		<Dialog title={files.length ? text.trashAsk(photosIn(files)) : text.deleteCopiesAsk(copies)} oncancel={() => (asking = null)}>
			<p>{files.length ? text.trashAskLead + (copies ? ' ' + text.copiesGoLead : '') : text.deleteCopiesLead(copies)}</p>
			{#if markFailed}<p class="failed">{markFailed}</p>{/if}
			{#snippet actions()}
				<SecondaryButton onclick={() => (asking = null)}>{text.cancel}</SecondaryButton>
				<PrimaryButton danger onclick={() => asking && act(asking.act, asking.photos)}>{files.length ? text.moveToTrash : text.deleteIt}</PrimaryButton>
			{/snippet}
		</Dialog>
	{/if}
	{#if presetting}
		<ApplyPreset
			photos={presetting}
			onclose={(done) => {
				const photos = presetting ?? [];
				presetting = null;
				if (!done) return;
				turned(new Map(photos.map((p, i) => [p.id, done.shown[i]])));
				// Offered only for what it changed: videos and newer edits are left.
				if (done.undo.photos?.length) applied = { line: text.presetOn(done.name, photosIn(done.undo.photos)), undo: done.undo };
			}}
		/>
	{/if}
	{#if dating}
		<GiveDate
			photos={dating}
			onclose={(moved) => {
				dating = null;
				if (moved) reload++;
			}}
		/>
	{/if}
	{#if emptying}
		<EmptyTrash
			photos={emptying}
			onclose={() => (emptying = null)}
			onemptied={(left) => {
				emptying = left.length > 0 ? left : null;
				reload++;
			}}
		/>
	{/if}
	{#if takingOut}
		<TakeOut
			count={list.length}
			onclose={(taken) => {
				takingOut = false;
				if (taken) reload++;
			}}
		/>
	{/if}
{/if}

<svelte:window onkeydown={key} />

<style>
	.lib {
		height: 100%;
		display: flex;
		flex-direction: column;
	}
	.fill {
		flex: 1;
		min-height: 0;
	}
	/* K1: the library's bar while photos are picked, over the grid. */
	.selbar {
		display: flex;
		align-items: center;
		/* A narrow window takes a second row, never a word on two lines. */
		flex-wrap: wrap;
		gap: var(--space-12);
		padding: var(--space-16) var(--space-40) var(--space-16) var(--space-24);
		border-bottom: 1px solid var(--line);
		background: var(--bg);
	}
	.selbar b {
		flex: 1;
		white-space: nowrap;
		font-size: var(--text-title-2);
		font-weight: var(--weight-bold);
		color: var(--fg);
	}
	.selbar .failed {
		font-size: var(--text-body);
	}
	.icon {
		width: var(--space-32);
		height: var(--space-32);
		display: grid;
		place-items: center;
		border-radius: var(--radius-8);
		color: var(--fg);
	}
	.icon:hover,
	.icon.open {
		background: var(--soft);
	}
	.selbar b small {
		margin-left: var(--space-8);
		font-size: var(--text-body);
		font-weight: var(--weight-regular);
		color: var(--muted);
	}
	.sep {
		width: var(--size-hairline);
		height: var(--size-control-sm);
		background: var(--line);
	}
	.push {
		flex: 1;
	}
	.empty {
		height: 100%;
		display: flex;
		flex-direction: column;
		padding: 0 var(--space-40) var(--space-40);
	}
	.none {
		flex: 1;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: var(--space-12);
		color: var(--muted);
	}
	.none b {
		font-size: var(--text-title-2);
		color: var(--fg);
	}
	.top {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: var(--space-16);
	}
	.head {
		padding: var(--space-32) 0 var(--space-8);
	}
	/* IM2: the way back to Imports beside the title and its line. */
	.head.back {
		display: flex;
		align-items: flex-start;
		gap: var(--space-16);
	}
	.words {
		flex: 1;
		min-width: 0;
	}
	h1 {
		font-size: var(--text-display);
		font-weight: var(--weight-bold);
		color: var(--fg);
	}
	p {
		margin-top: var(--space-8);
		font-size: var(--text-body);
		color: var(--muted);
	}
	.stack {
		display: inline-grid;
	}
	.stack > span {
		grid-area: 1 / 1;
	}
	.out {
		display: flex;
		gap: var(--space-16);
		align-items: center;
		margin-top: var(--space-16);
	}
	.out span {
		font-size: var(--text-callout);
		color: var(--muted);
	}
	.state {
		display: inline-flex;
		align-items: center;
		gap: var(--space-4);
		font-weight: var(--weight-medium);
	}
	.state.ok {
		color: var(--ok);
	}
	.state.missing {
		color: var(--warn);
	}
	.state.arriving {
		color: var(--accent);
	}
	:global(.narrow) h1 {
		font-size: var(--text-large-title);
	}
</style>
