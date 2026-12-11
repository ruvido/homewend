// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Where the window is, as an address: the back button and a reload keep it.
import { VIEWS, type Place } from './library.js';

/** A phone's folder as the engine names it, "<phone>/<id>", and back; as a
 *  list of photos is asked for it, "folder:<phone>/<id>". */
export const folderPath = (phone: string, id: string) => `${phone}/${id}`;
export const folderPlace = (phone: string, id: string) => 'folder:' + folderPath(phone, id);
/** As a list of photos is asked for an import's, "import:<id>". */
export const importPlace = (id: string) => 'import:' + id;
export function folderAt(path: string) {
	const at = path.indexOf('/');
	return { phone: path.slice(0, at), id: path.slice(at + 1) };
}

export function urlOf(p: Place): string {
	switch (p.kind) {
		case 'all':
			return '/library';
		case 'year':
			return `/library?year=${encodeURIComponent(p.label)}`;
		case 'album':
			return `/library?album=${encodeURIComponent(p.id)}`;
		case 'folder':
			return `/library?folder=${encodeURIComponent(folderPath(p.phone, p.id))}`;
		case 'missing':
		case 'archive':
		case 'trash':
		case 'favorites':
		case 'videos':
			return `/library?${p.kind}`;
		case 'phones':
			return '/phones';
		case 'import':
			return `/library?import=${encodeURIComponent(p.id)}`;
		case 'imports':
			return '/imports';
		case 'settings':
			return '/settings';
		case 'none':
			return '/library';
	}
}

/** Choose, on the account it was opened for; with a year (0: none picked
 *  yet), the page that lists the account's years. */
export const chooseUrl = (account: string, year?: number) =>
	year === undefined
		? `/choose?account=${encodeURIComponent(account)}`
		: `/choose/year?account=${encodeURIComponent(account)}${year ? `&year=${year}` : ''}`;

export function placeOf(url: { pathname: string; searchParams: { has(k: string): boolean; get(k: string): string | null } }): Place {
	const q = url.searchParams;
	if (url.pathname.startsWith('/settings')) return { kind: 'settings' };
	if (url.pathname.startsWith('/phones')) return { kind: 'phones' };
	if (url.pathname.startsWith('/imports')) return { kind: 'imports' };
	if (!url.pathname.startsWith('/library')) return { kind: 'none' };
	if (q.has('album')) return { kind: 'album', id: q.get('album') ?? '' };
	if (q.has('import')) return { kind: 'import', id: q.get('import') ?? '' };
	if (q.has('folder')) return { kind: 'folder', ...folderAt(q.get('folder') ?? '') };
	const view = VIEWS.find((v) => q.has(v));
	if (view) return { kind: view };
	if (q.has('year')) return { kind: 'year', label: q.get('year') ?? '' };
	return { kind: 'all' };
}
