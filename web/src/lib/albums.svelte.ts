// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Albums made and changed in the window (canvas AL1-AL8): what the sidebar,
// the selection, the viewer and an album's page do to them, in one place.
// The sidebar shows each change at once; the engine's list follows.
import { goto } from '$app/navigation';
import { app, refresh, say } from '#lib/app.svelte.js';
import { albumOnPhone, changeAlbums, photosIn, type PhotoKey } from '#lib/api.js';
import type { Album } from '#lib/library.js';
import type { MenuItem } from '#lib/components/Menu.svelte';
import { urlOf } from '#lib/places.js';
import { carriedBy } from '#lib/photos.js';
import { text } from '#lib/strings.js';

/** A row of the sidebar being named: id '' a new album, made with photos
 *  when there are some, taken out of from when it is a move (AL1, AL7, AL8). */
export interface Naming {
	id: string;
	photos: PhotoKey[];
	from?: string;
}

/** The albums' menu open (AL2, AL3, AL4f): under anchor, or at the pointer;
 *  a pick puts photos in, or moves them out of from. here: the album shown,
 *  left out of the menu. done: they left from; what it gives back puts them
 *  back on the page, for Undo. */
export interface Picking {
	anchor: HTMLElement;
	at?: { x: number; y: number };
	photos: PhotoKey[];
	here?: string;
	from?: string;
	done?: Leaving;
}
/** Photos gone from the page shown, at once; what it gives back brings them back. */
type Leaving = (photos: PhotoKey[]) => () => void;

const RECENT = 'recentAlbums';
function remembered(): string[] {
	try {
		return JSON.parse(localStorage.getItem(RECENT) ?? '[]');
	} catch {
		return [];
	}
}

export const albums = $state({
	naming: null as Naming | null,
	picking: null as Picking | null,
	/** Delete asked of an album (AL4c, AL4d); phone: it leaves a phone too. */
	deleting: null as { album: Album; phone: boolean } | null,
	/** Add photos from an empty album (AL1b): Add to album puts them there. */
	aimed: '',
	/** The albums photos went in last, newest first: the menu's Recent. */
	recent: remembered()
});

/** An album of the sidebar, by id. */
export const albumOf = (id: string) => app.overview?.albums.find((a) => a.id === id);

// The sidebar's albums changed as the engine will have them: its next
// overview says the same, the counts of what went in exactly.
function shown(change: (list: Album[]) => Album[]) {
	if (app.overview) app.overview = { ...app.overview, albums: change(app.overview.albums) };
}
const counted = (id: string, by: number) => (list: Album[]) => list.map((a) => (a.id === id ? { ...a, count: Math.max(0, a.count + by) } : a));

function used(id: string) {
	albums.recent = [id, ...albums.recent.filter((r) => r !== id)].slice(0, 3);
	try {
		localStorage.setItem(RECENT, JSON.stringify(albums.recent));
	} catch {
		// Recent is a convenience: without storage, it lasts until the window closes.
	}
}

export function newAlbum(photos: PhotoKey[] = [], from?: string) {
	albums.naming = { id: '', photos, from };
}
export function rename(id: string) {
	albums.naming = { id, photos: [] };
}

/** The name typed kept: the album made, with its photos, and opened; or
 *  renamed. None, or the same, changes nothing. The field stays until the
 *  row with the name takes its place (AL1b, AL7); one that fails says so. */
let keeping = false;
export async function keepName(typed: string) {
	const n = albums.naming;
	const name = typed.trim();
	if (!n || keeping) return;
	if (!name || name === albumOf(n.id)?.name) return void (albums.naming = null);
	keeping = true;
	let id = n.id;
	try {
		if (n.id) await changeAlbums([{ id: n.id, name }]);
		else id = (await changeAlbums([{ name, in: n.photos }, ...(n.from ? [{ id: n.from, out: n.photos }] : [])])).ids[0];
	} catch {
		say(text.markFailed);
		return;
	} finally {
		keeping = false;
		// Another name begun meanwhile stays.
		if (albums.naming === n) albums.naming = null;
	}
	if (n.id) return shown((list) => list.map((a) => (a.id === id ? { ...a, name } : a)));
	used(id);
	shown((list) => [...(n.from ? counted(n.from, -photosIn(n.photos))(list) : list), { id, account: '', name, folder: '', count: photosIn(n.photos) }]);
	await goto(urlOf({ kind: 'album', id }));
}

/** Photos put in the album id. */
export async function addTo(id: string, photos: PhotoKey[]) {
	await changeAlbums([{ id, in: photos }]);
	used(id);
	// Counted by the engine: photos already in the album are not added twice.
	await refresh();
}

// Photos moved out of one album into another, either may be none, the
// counts shown as they will be: what Remove, Move and their Undo do.
async function move(photos: PhotoKey[], from: string, to: string) {
	await changeAlbums([...(from ? [{ id: from, out: photos }] : []), ...(to ? [{ id: to, in: photos }] : [])]);
	const n = photosIn(photos);
	shown((list) => counted(to, n)(counted(from, -n)(list)));
}
// Undo: the photos back on the page at once, then where they were.
const undo = (back: (() => void) | undefined, run: () => Promise<void>) => () => {
	back?.();
	run().catch(() => say(text.markFailed));
};

/** Photos taken out of the album id, at once, with Undo (AL4e); done: they
 *  leave the page. */
export async function removeFrom(id: string, photos: PhotoKey[], done?: Leaving) {
	await move(photos, id, '');
	say(text.removedFromAlbum, undo(done?.(photos), () => move(photos, '', id)));
}

/** A photo made the album id's cover, as each library has it (copies): on
 *  the phones' Albums too. Undo: the one before is again. */
export async function makeCover(id: string, copies: PhotoKey[]) {
	await changeAlbums([{ id, cover: copies }]);
	say(text.coverSet, undo(undefined, () => changeAlbums([{ id, cover: copies, uncover: true }]).then(() => {})));
}

/** Photos moved out of the album from into to, with Undo (AL4g). */
export async function moveTo(from: string, to: string, photos: PhotoKey[], done?: Leaving) {
	await move(photos, from, to);
	used(to);
	say(text.movedTo(albumOf(to)?.name ?? ''), undo(done?.(photos), () => move(photos, to, from)));
}

/** Delete asked: whether a phone has it is known before the question. */
export async function askDelete(id: string) {
	const album = albumOf(id);
	if (!album) return;
	const { phone } = await albumOnPhone(id).catch(() => ({ phone: false }));
	albums.deleting = { album, phone };
}

/** The album deleted for good; its photos stay. */
export async function deleteAlbum(id: string) {
	await changeAlbums([{ id, gone: true }]);
	albums.deleting = null;
	shown((list) => list.filter((a) => a.id !== id));
}

/** An album's two actions, from its ⋯ and its row's right-click (AL4, AL6). */
export const albumActions = (id: string, extra: MenuItem[] = []): MenuItem[] => [
	{ icon: 'pencil', label: text.renameMenu, trailing: text.keys.rename, run: () => rename(id) },
	...extra,
	{ separator: true },
	{ icon: 'folder-x', label: text.deleteIt, danger: true, run: () => askDelete(id) }
];

/** Twelve albums or more, the menu has a search and the recent ones (AL2b). */
const SEARCHED = 12;

const choices = (p: Picking) => (app.overview?.albums ?? []).filter((a) => a.id !== p.here);

/** The albums' menu of a pick: New album first, then the albums, the one the
 *  photos leave left out; with a query, only the albums it finds. */
export function albumItems(p: Picking, query = ''): MenuItem[] {
	const all = choices(p);
	const row = (a: Album): MenuItem => ({
		label: a.name,
		trailing: a.count.toLocaleString('en'),
		run: () => {
			const go = p.from ? moveTo(p.from, a.id, p.photos, p.done) : addTo(a.id, p.photos);
			go.catch(() => say(text.markFailed));
		}
	});
	const q = query.trim().toLowerCase();
	if (q) return all.filter((a) => a.name.toLowerCase().includes(q)).map(row);
	const head: MenuItem[] = [{ icon: 'plus-lg', label: text.newAlbumEllipsis, run: () => newAlbum(p.photos, p.from) }, { separator: true }];
	if (all.length < SEARCHED) return [...head, ...all.map(row)];
	const recent = albums.recent.map((id) => all.find((a) => a.id === id)).filter((a): a is Album => !!a);
	return [
		...head,
		...(recent.length ? [{ section: text.recentAlbums }, ...recent.map(row), { separator: true } as const] : []),
		{ section: text.allAlbums },
		...all.map(row)
	];
}

/** The menu searches past twelve albums. */
export const searched = (p: Picking) => choices(p).length >= SEARCHED;

/** A sidebar album that takes photos dragged onto it from the grid (AL1b),
 *  marked .drop while they are over it. */
export function droppable(node: HTMLElement, id: string) {
	// Entered and left once for each thing inside it: the mark goes with the last.
	let inside = 0;
	const mark = (on: boolean) => node.classList.toggle('drop', on);
	const enter = (e: DragEvent) => {
		if (!carriedBy(e)) return;
		inside++;
		mark(true);
		over(e);
	};
	const over = (e: DragEvent) => {
		if (!carriedBy(e)) return;
		e.preventDefault();
		e.dataTransfer!.dropEffect = 'copy';
	};
	const leave = () => inside > 0 && --inside === 0 && mark(false);
	const drop = (e: DragEvent) => {
		inside = 0;
		mark(false);
		const photos = carriedBy(e);
		if (!photos) return;
		e.preventDefault();
		addTo(id, photos).catch(() => say(text.markFailed));
	};
	const on: [string, (e: DragEvent) => void][] = [['dragenter', enter], ['dragover', over], ['dragleave', leave], ['drop', drop]];
	for (const [k, f] of on) node.addEventListener(k, f as EventListener);
	return {
		update: (next: string) => void (id = next),
		destroy: () => on.forEach(([k, f]) => node.removeEventListener(k, f as EventListener))
	};
}
