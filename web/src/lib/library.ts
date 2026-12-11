// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// What the sidebar shows, for any number of people and Google accounts.

export interface Account {
	id: string;
	name: string;
	email: string;
	/** A person's: whether their photos are in what the window shows. */
	shown?: boolean;
	/** The person's place in the engine's profiles: their colour. */
	index?: number;
}

/** "arriving": a running download still brings photos of the year. */
export type YearState = 'arriving' | 'none';

export interface Year {
	/** A year, or a bucket the engine names ("Still sorting", "No date"). */
	label: string;
	count: number;
	state: YearState;
}

export interface Album {
	id: string;
	account: string;
	name: string;
	/** The folder an import made it of; none for a phone's. */
	folder: string;
	count: number;
}

/** A paired phone's folder (docs/marks.md, "Phone folders"); hidden: its
 *  photos are out of All photos, on the phone too. */
export interface Folder {
	phone: string;
	id: string;
	name: string;
	hidden: boolean;
	count: number;
}

/** A phone's folders, under its name. */
export interface PhoneFolders {
	phone: string;
	name: string;
	folders: Folder[];
}

export interface Sidebar {
	/** The people, each a profile: a folder of the library. */
	people: Account[];
	accounts: Account[];
	total: number;
	years: Year[];
	albums: Album[];
	folders: PhoneFolders[];
	archived: number;
	trashed: number;
	favorites: number;
	videos: number;
	/** Photos whose file is gone from the library. */
	missing: number;
}

/** The library's views besides the grid, a year and an album: the photos
 *  whose file is gone, the archived (out of the grid, still in their
 *  albums), those in the Trash, those with
 *  a heart and the videos (archived or not). Each is its address's key. */
export const VIEWS = ['missing', 'archive', 'trash', 'favorites', 'videos'] as const;
export type View = (typeof VIEWS)[number];
export const isView = (kind: string): kind is View => (VIEWS as readonly string[]).includes(kind);

/** Where the window is: one row of the sidebar is this. */
export type Place =
	| { kind: 'all' }
	| { kind: 'year'; label: string }
	| { kind: 'album'; id: string }
	| { kind: 'folder'; phone: string; id: string }
	| { kind: View }
	| { kind: 'phones' }
	| { kind: 'imports' }
	/** The photos one import placed (IM2), opened from Imports. */
	| { kind: 'import'; id: string }
	| { kind: 'settings' }
	/** A screen of its own, no row of the sidebar: choose, the download. */
	| { kind: 'none' };

/** The albums by account, in the accounts' order; those the library ties to
 *  no account, a phone's among them, first and with no header. */
export function albumGroups(albums: Album[], accounts: Account[]): { account: Account | null; albums: Album[] }[] {
	const loose = albums.filter((al) => !al.account);
	return [
		...(loose.length > 0 ? [{ account: null, albums: loose }] : []),
		...accounts.map((a) => ({ account: a, albums: albums.filter((al) => al.account === a.id) })).filter((g) => g.albums.length > 0)
	];
}

export function samePlace(a: Place, b: Place): boolean {
	return JSON.stringify(a) === JSON.stringify(b);
}

// People are told apart by colour, taken in order from the theme.
const colours = ['--accent', '--fg', '--ok', '--warn', '--err', '--folder', '--chip'].map((c) => `var(${c})`);
export const colourOf = (index: number) => colours[index % colours.length];

/** One letter for an avatar: the address's first, or a name's initials. */
export function initials(name: string): string {
	if (name.includes('@')) return name[0].toUpperCase();
	return name
		.split(/\s+/)
		.filter(Boolean)
		.slice(0, 2)
		.map((w) => w[0].toUpperCase())
		.join('');
}

/** How many of a list show before "N more". */
export const FOLD = { people: 4, years: 4, albums: 3 } as const;
