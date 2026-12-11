// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// How an import is named, wherever it is: a row of Imports (IM1), the head
// of its photos (IM2).
import { getTakeouts, type ImportRecord, type Takeout } from './api.js';
import { app } from './app.svelte.js';
import type { IconName } from './icons.js';
import { text } from './strings.js';

/** Each account's takeouts as last read, kept while the window is open. */
export const seen = new Map<string, Takeout[]>();

/** What a takeout holds: its year, all photos, or the years its list says. */
export function holds(t: Takeout, reading = false): string {
	if (t.known) return t.year ? text.holdsYear(t.year) : text.holdsAll;
	const y = t.years ?? [];
	if (y.length === 1) return y[0];
	if (y.length > 1) return `${y[0]}–${y[y.length - 1]}`;
	return reading ? text.reading : text.holdsUnknown;
}

/** An account's person: the profile its photos go in. */
export const personOf = (account: string) => app.overview?.accounts.find((a) => a.id === account)?.profile ?? '';

export const takeoutName = (person: string, t: Takeout, reading = false) => [person, holds(t, reading)].filter(Boolean).join(' · ');

export const iconOf: Record<ImportRecord['kind'], IconName> = {
	takeout: 'cloud-arrow-down',
	folder: 'folder',
	card: 'sd-card',
	aperture: 'collection'
};

/** The name of r as the engine kept it: its own, or whose takeout it is. */
export const recordName = (r: ImportRecord) => r.name || [r.profile, text.holdsUnknown].filter(Boolean).join(' · ');

/** The name of r: its own, or, a takeout from Google's, as its account's
 *  list says it; this computer's list when Google's was not read yet. */
export async function nameOf(r: ImportRecord): Promise<string> {
	if (r.name) return r.name;
	const accounts = app.overview?.accounts ?? [];
	for (const a of accounts) {
		const t = seen.get(a.id)?.find((t) => t.Job === r.id);
		if (t) return takeoutName(a.profile, t);
	}
	for (const a of accounts) {
		const t = (await getTakeouts(a.id, true).catch(() => [])).find((t) => t.Job === r.id);
		if (t) return takeoutName(a.profile, t);
	}
	return recordName(r);
}
