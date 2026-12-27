// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// The engine, as the page reaches it: one function per call of internal/web.

import type { Curves } from './develop.js';
import type { IconName } from './icons.js';
import type { PhoneFolders, View } from './library.js';

export type Theme = 'system' | 'light' | 'dark';

export interface Settings {
	theme?: Theme;
	/** The profiles whose photos the window leaves out. */
	hidden?: string[];
	/** The profile of each account, by id, once it has been asked. */
	profiles?: Record<string, string>;
	/** The ways to edit a photo saved in the editor, the last saved last. */
	presets?: Preset[];
}
/** A saved way to edit a photo: every tool, by its name in an edit, its curves, and never the crop. */
export interface Preset {
	id: string;
	name: string;
	adjust: Record<string, number>;
	curves?: Curves;
}

export interface AccountInfo {
	/** "google/<email>" */
	id: string;
	service: string;
	email: string;
	/** Whose photos they are: the folder of the library they go in. */
	profile: string;
}

export interface Overview {
	accounts: AccountInfo[];
	total: number;
	years: { year: string; count: number }[];
	/** Each by its id; folder is the one an import made, none for a phone's. */
	albums: { id: string; account: string; name: string; folder: string; count: number }[];
	/** The paired phones' folders, by phone. */
	folders: PhoneFolders[];
	/** The photos of the people shown in the Archive, in the Trash, with a heart, and the videos. */
	archived: number;
	trashed: number;
	favorites: number;
	videos: number;
	/** Those there are, for an import to choose among; the one it goes to when none is named, "" when asked. */
	profiles: string[];
	profile: string;
	/** By year ("" for no date), the photos whose file is gone. */
	missing: Record<string, number>;
	/** The library folder, when it is not there: nothing is counted. */
	gone?: string;
}

/** A call the engine refused; status 401 means Google signed the account out. */
export class ApiError extends Error {
	constructor(
		readonly status: number,
		message: string
	) {
		super(message);
	}
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
	const res = await fetch(path, {
		method,
		headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
		body: body === undefined ? undefined : JSON.stringify(body)
	});
	if (!res.ok) throw new ApiError(res.status, `${method} ${path}: ${res.status} ${await res.text()}`);
	return res.json();
}

export const getSettings = () => call<Settings>('GET', '/api/settings');
export const putSettings = (s: Partial<Settings>) => call<Settings>('PUT', '/api/settings', s);
export const putProfile = (account: string, profile: string) =>
	call<{ profile: string }>('PUT', `/api/profile?account=${encodeURIComponent(account)}`, { profile });
/** Renames a profile: its folder in the library, and all that names it. */
export const renameProfile = (from: string, to: string) => call<unknown>('POST', '/api/profile/rename', { from, to });
export const getOverview = () => call<Overview>('GET', '/api/overview');
/** Moves each time the library's catalog changes, whoever changed it; with it, the thumbnails being made, the phones backing up and the raw files being developed. */
export const getChanges = () => call<{ changes: string; thumbs: Thumbs; emptying: Emptying; backups: Backing[]; developing: Developing; importing: ImportNow | null }>('GET', '/api/changes');
/** A phone's backup: going, or halted by Pause on the phone, or by the phone gone. */
export type Backing = { id: string; name: string; done: number; of: number; state?: 'reading' | 'paused' | 'stopped' };
/** How many of the photos an Empty Trash was asked for it has done; of is 0 while none runs. */
export type Emptying = { done: number; of: number };
/** An import with a screen to go back to: reading its folder, copying, waiting for its card, or read and not yet copied. */
export type ImportNow = { name: string; doing: 'reading' | 'importing' | 'waiting' | 'ready'; n: number; of: number };
/** How many photos of the library have their thumbnail: made in the background. */
export type Thumbs = { done: number; of: number };
/** The library's raw files being developed: done of of; now, those being developed or next for the window or a phone; recent, the last developed. */
export type Developing = Thumbs & { now: string[]; recent: string[] };
/** Opens the system browser on Google's sign-in and waits for it. */
export const login = (account?: string) =>
	call<AccountInfo>('POST', '/api/login' + (account ? `?account=${encodeURIComponent(account)}` : ''));

/** A photo of one library: its content, and whose library it is in. The same
 *  content in two libraries is two photos. */
export interface PhotoKey {
	hash: string;
	profile: string;
	/** A copy of the photo: a second edit of its file, with its own heart (docs/edit.md, "Copies"). */
	copy?: string;
}
const keyOf = ({ hash, profile, copy }: PhotoKey): PhotoKey => ({ hash, profile, copy });
/** What a list and a selection know a photo or a copy by: its library, its content, its copy. */
export const idOf = ({ hash, profile, copy }: PhotoKey) => `${profile}/${hash}` + (copy ? `/${copy}` : '');
// Each profile's end of an address, put together once: a tile's is asked at
// every row that scrolls in.
const ends = new Map<string, string>();
function of(p: PhotoKey) {
	let end = ends.get(p.profile);
	if (end === undefined) ends.set(p.profile, (end = '?profile=' + encodeURIComponent(p.profile)));
	return p.hash + end;
}
// With its copy: for what the engine keeps of each copy, its turn and its edit.
// The pictures' addresses leave it out: a copy's picture is told by its edit.
const ofCopy = (p: PhotoKey) => of(p) + (p.copy ? `&copy=${encodeURIComponent(p.copy)}` : '');

/** Its picture as it is shown, small or at the size of a screen; and its own file. */
export const pictureOf = (p: PhotoKey & Shown, what: 'thumb' | 'preview' = 'thumb') =>
	`/api/${what}/${of(p)}` + (p.edit ? `&edit=${p.edit}` : '') + (p.positive ? `&positive=${p.positive}` : '');
export const originalOf = (p: PhotoKey) => `/api/original/${of(p)}`;

/** How a photo is shown. */
export interface Shown {
	/** Quarter turns anticlockwise the person gave it, of one with no edit. */
	turn?: number;
	/** Names its edit: another, and its pictures are others. */
	edit?: string;
	/** Its edit was made by a newer Homewend: shown as it came, and not turned. */
	newer?: boolean;
	/** Names the print of a film negative it is shown as: another, and its pictures are others. */
	positive?: string;
	/** A film negative this computer prints: a scanner's TIFF, or a raw file where its helper is. */
	film?: boolean;
}

export interface GridPhoto extends PhotoKey, Shown {
	/** Its library and its content in one: what a list and a selection know it by. */
	id: string;
	/** Whose library's, by its place in the engine's profiles: none is the first. */
	of?: number;
	/** The engine's: the other libraries' copies of it in the list. */
	also?: GridPhoto[];
	/** A tile of a photo two or more libraries have (W2): each one's copy in
	 *  the list, in the order of the people, the tile showing the first. */
	copies?: GridPhoto[];
	name: string;
	taken?: string;
	/** How much of taken is a guess: Google's folder gave the year, the file's name the day or the time, another app the time. */
	guessed?: 'year' | 'day' | 'time';
	video?: boolean;
	/** A camera's raw file. */
	raw?: boolean;
	/** The video of the Live Photo it is the still of, by its hash: one tile. */
	live?: string;
	/** Its file is gone from the library, deleted or moved by hand. */
	missing?: boolean;
	/** In the Archive, shown in an album. */
	archived?: boolean;
	/** Given a heart. */
	favorite?: boolean;
	/** The app it came through (app: one with no badge of its own), or a screenshot. */
	origin?: 'whatsapp' | 'telegram' | 'signal' | 'instagram' | 'app' | 'screenshot';
	/** In All photos' list: out of it but for a search, its phones' folders hidden. */
	hidden?: boolean;
	/** What its app said of it, which a search finds beside its name: title, caption, place, keywords. */
	words?: string;
}

// Whose each photo is and its id, once as the list comes. The id names the
// person, not their place among the others: the next list may have more, and
// what is picked or open must not become someone else's.
// A photo of two libraries comes as one tile (W2), the others' copies on it.
export const asPhotos = ({ profiles, photos }: { profiles: string[]; photos: GridPhoto[] }) => {
	const named = (p: GridPhoto) => {
		p.profile = profiles[p.of ?? 0];
		p.id = idOf(p);
	};
	for (const p of photos) {
		named(p);
		if (!p.also) continue;
		p.also.forEach(named);
		p.copies = [{ ...p }, ...p.also];
	}
	return photos;
};

/** The copies a tile stands for: its own, or each person's. */
export const copiesOfTile = (t: GridPhoto) => t.copies ?? [t];
export const copiesOf = (tiles: GridPhoto[]) => tiles.flatMap(copiesOfTile);
/** How many photos copies are: a photo of two people is one. */
export const photosIn = (copies: PhotoKey[]) => new Set(copies.map((p) => p.hash)).size;
/** The tile is this copy, or holds it. */
export const holds = (t: GridPhoto | undefined, id: string) => !!t && (t.id === id || !!t.copies?.some((c) => c.id === id));
/** The tiles with their copies changed by change, which returns a copy
 *  untouched as it is; a tile shows its first copy. */
export const patched = (tiles: GridPhoto[], change: (p: GridPhoto) => GridPhoto) =>
	tiles.map((t) => {
		if (!t.copies) return change(t);
		const copies = t.copies.map(change);
		return copies.every((c, i) => c === t.copies![i]) ? t : { ...copies[0], copies };
	});

export function getPhotos(q: { year?: string; /** Its id, or a phone's folder (folderPlace). */ album?: string; noDate?: boolean; view?: View; /** The first of them; all when not given. */ limit?: number }) {
	const p = new URLSearchParams();
	if (q.limit) p.set('limit', String(q.limit));
	if (q.year) p.set('year', q.year);
	if (q.album) p.set('album', q.album);
	if (q.noDate) p.set('nodate', '1');
	if (q.view) p.set('view', q.view);
	return call<Parameters<typeof asPhotos>[0]>('GET', `/api/photos?${p}`).then(asPhotos);
}

/** What a photo's owner sets on it, from the selection's bar or the viewer:
 *  archived or in the Trash (on), or back. ask: Delete asks first (Q2). */
export type MarkState = 'archived' | 'trashed' | 'favorite';
export type MarkAct = { icon: IconName; label: string; state: MarkState; on: boolean; ask?: boolean };

/** Photos archived, put in the Trash or given a heart (on), or brought back. */
export const mark = (photos: PhotoKey[], state: MarkState, on: boolean) =>
	call<{ marked: number }>('POST', '/api/mark', { photos: photos.map(keyOf), state, on });

/** What the window does to an album: no id makes one, named name; on one
 *  there is, name renames it and gone deletes it; in and out are photos put
 *  in it and taken out. A copy is in an album through its file. */
export interface AlbumChange {
	id?: string;
	name?: string;
	gone?: boolean;
	in?: PhotoKey[];
	out?: PhotoKey[];
	/** A photo of it made its cover, in each library that has it; uncover: no more. */
	cover?: PhotoKey[];
	uncover?: boolean;
}
const fileOf = ({ hash, profile }: PhotoKey) => ({ hash, profile });
/** Album changes, in one write: each album's id, those made too. */
/** A phone's folder shown in All photos again, or hidden from it: on the phone too. */
export const showFolder = (phone: string, id: string, shown: boolean) => call<object>('POST', '/api/folders', { phone, id, shown });

export const changeAlbums = (changes: AlbumChange[]) =>
	call<{ ids: string[] }>('POST', '/api/albums', { changes: changes.map((c) => ({ ...c, in: c.in?.map(fileOf), out: c.out?.map(fileOf), cover: c.cover?.map(fileOf) })) });
/** Whether deleting the album takes it off a phone too. */
export const albumOnPhone = (id: string) => call<{ phone: boolean }>('GET', `/api/albums/${encodeURIComponent(id)}/phone`);

/** Photos shown in the Trash deleted for good; those that could not be are left in it. */
export const emptyTrash = (photos: PhotoKey[]) => call<{ left: PhotoKey[] }>('POST', '/api/trash/empty', { photos: photos.map(keyOf) });

export interface JobState {
	running: boolean;
	year: number;
	stage?: string;
	export?: string;
	parts: number;
	of: number;
	done: number;
	total: number;
	years: { year: string; arrived: number; of: number }[];
	retry?: string;
	/** When the stage began, as the engine saw it. */
	stageSince?: string;
	finished?: boolean;
	lastLooked?: string;
	unassigned: number;
	error?: string;
	problem?: 'signed-out' | 'no-space' | 'expired' | 'not-offered' | 'password-closed';
	/** With not-offered: the years Google has photos of. */
	offered?: number[];
	need?: number;
	free?: number;
}

const q = (o: Record<string, string | number | undefined>) =>
	new URLSearchParams(
		Object.entries(o).filter(([, v]) => v !== undefined && v !== '') as [string, string][]
	).toString();

/** How many photos and videos an account has on Google, by year, newest first. */
export interface YearCount {
	year: number;
	items: number;
	videos: number;
}
export interface YearCounts {
	counted?: string;
	years?: YearCount[];
	/** Old: counted again in the background, this one shown meanwhile. */
	stale?: boolean;
	counting: boolean;
	error?: string;
}
export const getYears = (account: string) => call<YearCounts>('GET', `/api/years?${q({ account })}`);
export const countYears = (account: string) => call<Record<string, never>>('POST', `/api/years?${q({ account })}`);
/** A phone paired with this computer (docs/phone.md). */
export type Phone = {
	id: string;
	name: string;
	profile: string;
	paired: string;
	seen?: string;
	backup?: string;
	photos: number;
	left?: number;
	paused?: boolean;
	/** The newest permit the license server gave it. */
	permit?: string;
	/** A seat it waits for the server to answer. */
	seat?: boolean;
	/** Why the license server gave it no permit (docs/license.md, "Who does what"). */
	permitError?: 'trial_used' | 'no_seat' | 'other_person' | 'no_changes';
};
/** A phone no longer paired: what it brought, and where it was unpaired. */
export type Unpaired = { name: string; profile: string; paired: string; unpaired: string; photos: number; by: 'phone' | 'computer' };
export const getPhones = () => call<{ phones: Phone[]; unpaired: Unpaired[]; pairing: boolean; unreachable?: boolean }>('GET', '/api/phones');
export const startPairing = (profile: string) => call<{ qr: string }>('POST', '/api/phones/pair', { profile });
export const stopPairing = () => call<null>('DELETE', '/api/phones/pair');
export const unpair = (id: string) => call<null>('DELETE', `/api/phones/${encodeURIComponent(id)}`);
/** A plan sold, as docs/license.md names them. */
export type Plan = 'monthly' | 'yearly' | 'lifetime' | 'family';
/** The library's license, as the license server keeps it (docs/license.md). */
export type License = {
	plan: Plan | 'none' | 'trial' | 'beta';
	state: 'none' | 'active' | 'grace' | 'expired';
	/** Unix seconds; none for a plan paid once. The beta's: the day it ends, once set. */
	expires: number | null;
	seats: number;
	phones: { phone: string; expires: number }[] | null;
	/** The seller's page to cancel or change a monthly or yearly plan. */
	manage: string | null;
};
/** A plan's price as the server sells it now: price is a decimal string, was
 *  the full price an offer is struck through from. */
export type Price = { plan: Plan; price: string; currency: string; was?: string };
/** 503: the license server did not answer. */
export const getLicense = () => call<License>('GET', '/api/license');
/** 503: the license server did not answer. */
export const getPlans = () => call<{ plans: Price[] }>('GET', '/api/license/plans');
export const checkout = (plan: Plan) => call<{ url: string }>('POST', '/api/license/checkout', { plan });
export const getKit = () => call<{ words: string[] }>('GET', '/api/license/kit');
/** Of the words typed, those of no Recovery Kit by index, and whether the 12 are a kit's. */
export const checkWords = (words: string[]) => call<{ bad: number[]; kit: boolean }>('POST', '/api/license/words', { words });
/** 400: not a kit's words; 409: the library has a plan of its own; 503: the server did not answer. */
export const restoreKit = (words: string[]) => call<null>('POST', '/api/license/restore', { words });
/** Its disk's bytes: free, of total, and what the library's photos, raw files and videos take. */
export const getLibrary = () => call<{ dir: string; free: number; total?: number; photos?: number; raw?: number; videos?: number }>('GET', '/api/library');
/** Takes out of its library the photo whose file is gone, or with none every one; keepOut keeps them out of the imports. */
export const takeOutMissing = (photo: PhotoKey | undefined, keepOut: boolean) =>
	call<{ taken: number }>('POST', '/api/missing/out', { photo: photo && keyOf(photo), keep_out: keepOut });
/** A folder the library may be kept in, as the engine finds it (engine.Place). */
export interface LibraryPlace {
	dir: string;
	free: number;
	library: boolean;
	apart: boolean;
	writable: boolean;
}
/** Where the library would be kept, dir chosen; with none, the place proposed. */
export const getPlace = (dir?: string) => call<LibraryPlace>('GET', `/api/library/place?${q({ dir })}`);
export const putLibrary = (dir: string) => call<{ dir: string }>('PUT', '/api/library', { dir });
export const startGet = (o: { account: string; year?: number; export?: string; fresh?: boolean; again?: boolean }) =>
	call<JobState>(
		'POST',
		`/api/get?${q({ account: o.account, year: o.year, export: o.export, new: o.fresh ? '1' : undefined, again: o.again ? '1' : undefined })}`
	);
export const getJob = (account: string) => call<JobState>('GET', `/api/job?${q({ account })}`);
export const stopJob = (account: string) => call<JobState>('POST', `/api/job/stop?${q({ account })}`);

export interface Takeout {
	id: string;
	Job: string;
	status: 'preparing' | 'ready' | 'expired' | '';
	year: number;
	known: boolean;
	Created: string;
	Bytes: number;
	Parts: unknown[] | null;
	Expires: string;
	years?: string[];
	/** What of it the library holds; absent when it never came here. */
	local?: { profile: string; parts: number; of: number; bytes?: number; declared?: number; present?: number };
}

/** One import, as the engine keeps it: a takeout, a folder, a card, an
 *  app's library, and what it placed. */
export interface ImportRecord {
	/** A takeout's job, the same as its Takeout's Job. */
	id: string;
	kind: 'takeout' | 'folder' | 'card' | 'aperture';
	/** A card's or a folder's; empty for a takeout from Google. */
	name: string;
	/** A folder's path; a takeout's account, "google/<address>". */
	source: string;
	profile: string;
	at: string;
	ended: boolean;
	photos: number;
	videos: number;
}

export const getImports = () => call<ImportRecord[]>('GET', '/api/imports');

/** local: only what this computer knows, Google not asked; then no status is known. */
export const getTakeouts = (account: string, local = false) =>
	call<Takeout[]>('GET', `/api/takeouts?${q({ account, local: local ? '1' : undefined })}`);

export const logout = (account: string) => call<object>('POST', `/api/logout?${q({ account })}`);
export const getVersion = () => call<{ version: string }>('GET', '/api/about');

/** Where a photo is on disk: asked by the page, or by the shell at this url. */
export const pathURL = (p: PhotoKey) => `/api/path/${of(p)}`;
export const pathOf = (p: PhotoKey) => call<{ path: string }>('GET', pathURL(p));

export const folderOf = (o: { account?: string; profile?: string; year?: string; album?: string; noDate?: boolean }) =>
	call<{ path: string }>(
		'GET',
		`/api/folder?${q({ account: o.account, profile: o.profile, year: o.year, album: o.album, nodate: o.noDate ? '1' : undefined })}`
	);

export const getLatest = () => call<Parameters<typeof asPhotos>[0]>('GET', '/api/latest').then(asPhotos);
// The photos the last import's copy brought in, newest first.
export const getImported = () => call<Parameters<typeof asPhotos>[0]>('GET', '/api/import/arrived').then(asPhotos);
/** Dates given to the files of photos: a copy has its file's, which moves once. */
export const giveDates = (photos: PhotoKey[], when: string) =>
	call<{ moved: number }>('POST', '/api/dates', { photos: [...new Map(photos.map(({ hash, profile }) => [idOf({ hash, profile }), { hash, profile }])).values()], when });
/** What Convert negative is offered on: a film negative printed here, or one printed already, to show as it came. */
export const isNegative = (p: { film?: boolean; positive?: string }) => !!p.film || !!p.positive;
/** Film negatives shown printed, with the bounds of them all, or as they came. */
export const convertNegatives = (photos: PhotoKey[], on: boolean) => call<unknown>('POST', '/api/negative', { photos: photos.map(keyOf), on });
/** A quarter turn anticlockwise, or with right clockwise. */
export const turn = (p: PhotoKey, right: boolean) =>
	call<Shown>('POST', `/api/turn/${ofCopy(p)}` + (right ? '&right' : ''));
/** A copy of each photo, as it is shown: the copies made. */
export const makeCopies = (photos: PhotoKey[]) => call<{ copies: PhotoKey[] }>('POST', '/api/copy', { photos: photos.map(keyOf) });
/** A photo's edit, or its copy's, as its JSON object (null for none), the turn the computer gave the photo, drawn while it has none, and its versions, oldest first. */
export const getEdit = (p: PhotoKey) =>
	call<{ value: object | null; turn: number; versions: { at: number; value: object }[] }>('GET', `/api/edit/${ofCopy(p)}`);
/** Auto's six light tools for a photo, read under the crop of edit, its JSON (null for none), on its preview as the editor draws it. */
export const autoOf = (p: PhotoKey & Shown, edit: string | null) =>
	call<Record<string, number>>('POST', `/api/auto/${of(p)}` + (p.positive ? `&positive=${p.positive}` : ''), edit === null ? null : JSON.parse(edit));
/** Edits saved, or put back: each photo its own JSON, null for none; how each is shown now. */
export const saveEdits = (photos: PhotoKey[], edits: (string | null)[]) =>
	call<{ shown: Shown[] }>('POST', '/api/edits', { photos: photos.map(keyOf), edits: edits.map((e) => (e === null ? null : JSON.parse(e))) }).then((r) => r.shown);
/** What puts edits back as they were: those changed, and their edits. */
export type Undo = { photos: PhotoKey[] | null; edits: (object | null)[] | null };
/** A preset's tools and curves on photos picked, each keeping its crop: how each is shown now, and what Undo sends back. */
export const adjustPhotos = (photos: PhotoKey[], { adjust, curves }: Preset) =>
	call<{ shown: Shown[]; undo: Undo }>('POST', '/api/adjust', { photos: photos.map(keyOf), adjust, curves });
/** Edits put back as they were. */
export const undoEdits = (u: Undo) => call<{ shown: Shown[] }>('POST', '/api/edits', u).then((r) => r.shown);
/** A square picture turned as the person turned the photo. */
export const turned = (p: { turn?: number }) => (p.turn ? `rotate(${-90 * p.turn}deg)` : undefined);
export interface PhotoAbout {
	albums: string[];
	accounts: string[];
	local: string[];
	/** Where its date comes from. */
	dated: 'sidecar' | 'exif' | 'video' | 'given' | 'folder' | 'name' | 'nameday' | 'app' | 'saved' | 'folderday' | 'folderyear' | 'undated' | 'none';
	bytes: number;
	/** In the library. */
	path: string;
	/** What the app it came from said of it, when it did. */
	title?: string;
	caption?: string;
	keywords?: string[];
	place?: string;
	/** Where it was taken, in degrees. */
	latitude?: number;
	longitude?: number;
}
export const getAbout = (p: PhotoKey) =>
	call<PhotoAbout>('GET', `/api/about/${of(p)}`);

/** What a photo's file says of itself: its pixels, 0 when not known; its camera, '' when it does not say. */
export interface PhotoFile {
	width: number;
	height: number;
	camera: string;
}
export const getFile = (p: PhotoKey) => call<PhotoFile>('GET', `/api/file/${of(p)}`);

export const readContents = (account: string, exportId: string) =>
	call<{ years: string[] }>('POST', `/api/takeouts/contents?${q({ account, export: exportId })}`);

/** A disk with a camera's photos on it: a card, a camera, a phone. */
export interface Card {
	path: string;
	name: string;
}

/** Photos whose camera had the date wrong, and the date they were taken:
 *  the first of them by the camera's clock takes it, the others keep their
 *  distance from it. */
export interface Redate {
	/** Paths below the folder. */
	names: string[];
	/** A clock, written as UTC: "2025-09-14T10:21:00Z" is 10:21 where it was taken. */
	when: string;
}

/** A photo or video of the folder, as its camera dated it. */
export interface ImportFile {
	path: string;
	/** The camera's clock, as UTC; none, no date. */
	taken?: string;
	video?: boolean;
	/** Its group's folder. */
	group: string;
	/** It comes in, as the groups and the choice say. */
	in?: boolean;
	/** An image's size in pixels, in a group picked from; small: a few hundred at most, an icon, a logo. */
	width?: number;
	height?: number;
	small?: boolean;
	/** A preview whose original is not in its library's Masters: the only copy. */
	only?: boolean;
	/** Its camera wrote no date: taken is what its group's dating gives it. */
	undated?: boolean;
}

/** A group of the folder's photos: its own folders, a project, an app's previews. */
export interface ImportGroup {
	folder: string;
	kind: 'photos' | 'unsure' | 'project' | 'previews';
	/** What made it so: "package.json", "Lightroom". */
	mark?: string;
	/** Comes in whole. */
	in: boolean;
	photos: number;
	videos: number;
	in_library: number;
	first?: string;
	last?: string;
	/** Its Aperture previews whose original is nowhere in the folder: the only copies. */
	only_here?: number;
	/** Of its photos with no camera's date, when it has some. */
	dating?: GroupDating;
}

/** Where photos with no camera's date take theirs from, each its own: its
 *  file's name, the day the file was saved, its folder's name, nowhere. */
export type DateFrom = 'name' | 'saved' | 'folder' | 'none';

export interface GroupDating {
	undated: number;
	/** One of the options', none, or a date for them all, a clock written as UTC. */
	from: DateFrom | string;
	/** What each source can date: how many of them, and their first and last day; year, the year alone. */
	options: { from: Exclude<DateFrom, 'none'>; photos: number; first: string; last: string; year?: boolean }[];
}

/** Which groups come in: left out, brought in against their kind, photos picked one by one. */
export interface Choice {
	out: string[];
	in: string[];
	pick: string[];
}

/** What a look and its copy both count, and how it ends (the engine's library.Counts). */
export interface Counts {
	in_library: number;
	twins: number;
	/** Moved to a date given. */
	redated: number;
	/** Deleted from the library: left out, and brought back; those left out by path, and how many more. */
	deleted: number;
	brought_back: number;
	/** Of those that come in, the originals of photos the library has as an app's previews: each takes their place. */
	replaced?: number;
	/** Of those that come in, the ones another person's library holds, by that profile: no space. */
	shared?: Record<string, number>;
	deleted_names?: string[];
	deleted_more?: number;
	unreadable: number;
	/** Videos an app knew whose file is nowhere in the folder, by name. */
	missing_videos?: string[];
	/** The groups that stay out, by their kind or as chosen. */
	left_out?: (Omit<ImportGroup, 'in' | 'photos' | 'videos' | 'in_library'> & { files: number })[];
	outcome: Outcome;
}

export interface ImportPlan extends Counts {
	photos: number;
	videos: number;
	bytes: number;
	/** Of those already in, the ones known by name and size only: the copy reads them. */
	estimated?: number;
	files: ImportFile[];
	groups: ImportGroup[];
	/** Newest first; "" is the photos with no date. */
	years: { year: string; photos: number; videos: number; months?: { month: number; photos: number; videos: number }[] }[];
	/** What stays out, by its name at the folder's top: "FWUP0013.DAT", "FFDB/". */
	others: { name: string; files: number; bytes: number }[];
	/** Those left unnamed past the engine's limit; the files of all of them. */
	others_more?: number;
	other_files: number;
	/** Of those to copy, what the app they were kept in had set on them. */
	hearts?: number;
	archived?: number;
	turned?: number;
	edited?: number;
	/** Of those to copy, the app's own pictures of photos it changed as no edit here draws, each beside its photo. */
	beside?: number;
	/** Of those, the photos whose app edits come in kept, not drawn. */
	unapplied?: number;
}

export interface Imported extends Counts {
	placed: number;
	bytes: number;
	undated: number;
	/** Of those placed, a camera's raw files and the videos: the rest are photos. */
	raw: number;
	videos: number;
	/** Of those placed, dated by a guess: another app's date, a file's name. */
	guessed?: number;
	/** The albums they were filed in. */
	albums?: number;
}

/** In the library and checked, by year and month; year "" month 0, the undated. */
export type Filed = Record<string, Record<number, number>>;

/** How a look or a copy ends, decided by the engine. */
export type Outcome = 'new' | 'redated' | 'left-out' | 'deleted' | 'known-noted' | 'known' | 'unread' | 'empty';

/** What the page asks of a look or a copy; kept in the state for a copy taken up again. */
export interface ImportAsk {
	dir: string;
	/** Whose photos they are. */
	profile: string;
	redates?: Redate[];
	choice?: Choice | null;
	/** Where a group's undated photos take their dates from (GroupDating.from), by its folder; else as proposed. */
	dating?: Record<string, string>;
	/** Hard links, not copies. */
	link?: boolean;
	/** Photos deleted from the library to bring in again, by name, or "all". */
	bring_back?: string[];
	/** A takeout downloaded by hand: its zips, and its videos given bare; dir is then their folder. */
	zips?: string[];
	/** Asked again with another choice: counted from the last look, nothing read again. */
	recount?: boolean;
}

/** Among the names to bring back, every photo deleted from the library. */
export const BRING_ALL_BACK = 'all';

/** Where the window's import stands: the look at a folder, then the copy. */
export interface ImportState extends Partial<ImportAsk> {
	running: boolean;
	/** Whether dir was a card when the run began. */
	card?: boolean;
	/** How the folder is named on every screen. */
	top?: string;
	kind?: 'plan' | 'import' | 'takeout';
	/** The file being read or copied, n of of; done of total its bytes. Stage "keep": the files an app kept beside its photos, copied once they are in; "compare": an app's previews and their originals seen, n of of pictures. */
	stage?: 'catalog' | 'compare' | 'read' | 'copy' | 'keep' | 'unpack' | 'place';
	n: number;
	of: number;
	/** The photos an app's library listed, its records read first. */
	catalogued?: number;
	/** The pictures a look compared, an app's previews and originals, before its files were read. */
	compared?: number;
	name?: string;
	done: number;
	total: number;
	filed?: Filed;
	/** Of them, the videos, by year. */
	filedVideos?: Record<string, number>;
	/** The folder's bytes gone through, of all of them: the copy's pace. */
	moved: number;
	bytes: number;
	plan?: ImportPlan;
	/** The folder is on the library's disk: it can come in as hard links. */
	canLink?: boolean;
	imported?: Imported;
	/** The import a copy's photos are kept under (ImportRecord's id). */
	record?: string;
	stopped?: boolean;
	error?: string;
	problem?: 'no-link' | 'taken-out' | 'no-space' | 'busy' | 'library-gone' | 'unknown-name' | 'ambiguous-name';
	need?: number;
	free?: number;
}

export const getCards = () => call<Card[]>('GET', '/api/cards');
export const ejectCard = (path: string) => call<null>('POST', '/api/cards/eject', { path });
/** Runs what ran last once more, as it was asked: a card come back. */
export const againImport = () => call<ImportState>('POST', '/api/import/again');
export const planImport = (ask: ImportAsk) => call<ImportState>('POST', '/api/import/plan', ask);
export const startImport = (ask: ImportAsk) => call<ImportState>('POST', '/api/import', ask);
export const startTakeout = (zips: string[], profile: string) => call<ImportState>('POST', '/api/import/takeout', { zips, profile });
export const importThumbUrl = (path: string) => `/api/import/thumb?${q({ file: path })}`;
export const getImport = () => call<ImportState>('GET', '/api/import');
export const stopImport = () => call<ImportState>('POST', '/api/import/stop');
