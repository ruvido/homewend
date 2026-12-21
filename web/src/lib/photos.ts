// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// What is done to photos alike from a tile, a selection and the viewer: the
// right-click menu (canvas GV2-GV4), Copy, the drag out of the window.
import type { MenuItem } from '#lib/components/Menu.svelte';
import { pathOf, pathURL, pictureOf, type GridPhoto, type MarkAct, type PhotoKey } from '#lib/api.js';
import { say } from '#lib/app.svelte.js';
import { text } from '#lib/strings.js';

/** What a screen can do to the photos right-clicked: an action it has not
 *  is not offered. */
export interface PhotoActions {
	info?: () => void;
	favorite?: (on: boolean) => void;
	/** Add to album, its menu; Remove from album, in one (AL3b, AL4b): the Delete key's there. */
	album?: () => void;
	remove?: () => void;
	/** Use as cover, of one photo in an album. */
	cover?: () => void;
	edit?: () => void;
	rotate?: () => void;
	makeCopy?: () => void;
	date?: () => void;
	/** Archive, Unarchive, Delete, Restore: the page's for these photos. */
	acts?: MarkAct[];
	act?: (a: MarkAct) => void;
}

/** Delete, of a page's acts: the one that asks first, last in the menu. */
export const isDelete = (a: MarkAct) => a.state === 'trashed' && a.on;
/** Delete's key: ⌘⌫ where Delete alone takes the photo out of an album. */
export const deleteKey = (inAlbum: boolean) => (inAlbum ? text.keys.trash : text.keys.del);

/** The one menu of photos, in its groups; an edit greyed where it cannot be
 *  made, on several photos or on a video, as the phone does. */
export function photoItems(ps: GridPhoto[], on: PhotoActions): MenuItem[] {
	const one = ps.length === 1 ? ps[0] : undefined;
	const still = !!one && !one.video && !one.newer;
	const acts = on.act ? (on.acts ?? []) : [];
	const run = (a: MarkAct) => () => on.act!(a);
	const hearts = ps.every((p) => p.favorite);
	const groups: (MenuItem | false | undefined)[][] = [
		[
			!!window.shell && !ps.some((p) => p.missing) && { label: text.copyPhotos(ps.length, ps.every((p) => p.video)), trailing: text.keys.copy, run: () => copyPhotos(ps) },
			// Its folder, opened with the photo picked in it; of a missing one, where it was.
			one && { label: text.openInFolder, run: () => pathOf(one).then(({ path }) => window.shell?.showInFolder(path), () => {}) }
		],
		[
			one && on.info && { label: text.info, run: on.info },
			on.favorite && { label: hearts ? text.unfavorite : text.favorite, trailing: text.keys.favorite, run: () => on.favorite!(!hearts) },
			on.album && { label: text.addToAlbum, trailing: text.keys.addToAlbum, run: on.album },
			on.remove && { label: text.removeFromAlbum, trailing: text.keys.del, run: on.remove },
			one && on.cover && { label: text.useAsCover, run: on.cover }
		],
		[
			on.edit && { label: text.edit, disabled: !still, run: on.edit },
			on.rotate && { label: text.rotate, disabled: ps.every((p) => p.video || p.newer), run: on.rotate },
			on.makeCopy && { label: text.makeCopy, disabled: !one || one.video, run: on.makeCopy },
			on.date && { label: text.changeDateEllipsis, run: on.date }
		],
		acts.filter((a) => !isDelete(a)).map((a) => ({ label: a.label, run: run(a) })),
		acts.filter(isDelete).map((a) => ({ label: a.label, trailing: deleteKey(!!on.remove), danger: true, run: run(a) }))
	];
	return groups
		.map((g) => g.filter((i): i is MenuItem => !!i))
		.filter((g) => g.length > 0)
		.flatMap((g, i) => (i ? [{ separator: true } as const, ...g] : g));
}

/** Copy: the files, as the file manager copies them, on the system's
 *  clipboard, to paste in a folder, a chat or a mail; of one photo its
 *  picture as the viewer shows it too, its edit made, for what takes only a picture. */
export async function copyPhotos(ps: GridPhoto[]) {
	const abs = (u: string) => new URL(u, location.href).href;
	const one = ps.length === 1 && !ps[0].video ? abs(pictureOf(ps[0], 'preview')) : undefined;
	const copied = await window.shell?.copyFiles(ps.map((p) => abs(pathURL(p))), one).catch(() => false);
	// The Toast says what is done; nothing copied leaves the clipboard as it was.
	if (copied) say(text.copied);
}

// What the last drag carried: its file, and the photos it stands for.
let carried: { path: string; photos: PhotoKey[] } | null = null;

/** Dragged out of the window, a photo is its file, handed to the system's
 *  drag as the file manager hands one: the original goes where it is dropped.
 *  Dropped on an album in the window, it is photos, those picked with it. */
export function dragOut(e: DragEvent, p: GridPhoto, photos: PhotoKey[] = [p]) {
	e.preventDefault();
	pathOf(p).then(({ path }) => {
		carried = { path, photos };
		window.shell?.dragFile(path);
		// The drag over, a file dragged in from elsewhere later is not ours:
		// the first move with no button held says so.
		const over = (e: PointerEvent) => e.buttons === 0 && ((carried = null), removeEventListener('pointermove', over));
		addEventListener('pointermove', over);
	}, () => {});
}

/** The photos a drop over the window brings: those of a drag of ours, known
 *  by its file; none for anything else. Asked as it passes over (no file
 *  yet), whether one of ours may be. */
export function carriedBy(e: DragEvent): PhotoKey[] | null {
	if (!carried || !e.dataTransfer?.types.includes('Files')) return null;
	if (e.type !== 'drop') return carried.photos;
	const files = [...e.dataTransfer.files];
	const ours = files.length === 1 && window.shell?.pathOfFile(files[0]) === carried.path ? carried.photos : null;
	carried = null;
	return ours;
}
