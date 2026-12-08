// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// A phone's folders under Albums (canvas PF1-PF3): Show in All photos, the
// same option in the folder page's ⋯ and on its row's right-click. The phone
// takes it from its list; the sidebar shows it at once, the engine follows.
import { app, say } from '#lib/app.svelte.js';
import { showFolder } from '#lib/api.js';
import type { MenuItem } from '#lib/components/Menu.svelte';
import type { Folder } from '#lib/library.js';
import { text } from '#lib/strings.js';

/** A phone's folder of the sidebar, and the phone's name. */
export function phoneFolder(phone: string, id: string): (Folder & { phoneName: string }) | undefined {
	const p = app.overview?.folders.find((p) => p.phone === phone);
	const f = p?.folders.find((f) => f.id === id);
	return p && f ? { ...f, phoneName: p.name } : undefined;
}

function shown(phone: string, id: string, hidden: boolean) {
	if (!app.overview) return;
	app.overview = {
		...app.overview,
		folders: app.overview.folders.map((p) => (p.phone !== phone ? p : { ...p, folders: p.folders.map((f) => (f.id === id ? { ...f, hidden } : f)) }))
	};
}

/** Its one option: checked while its photos are in All photos. */
export function folderActions(phone: string, id: string): MenuItem[] {
	const f = phoneFolder(phone, id);
	if (!f) return [];
	return [
		{
			label: text.showInAllPhotos,
			check: !f.hidden,
			run: async () => {
				shown(phone, id, !f.hidden);
				try {
					await showFolder(phone, id, f.hidden);
				} catch {
					shown(phone, id, f.hidden);
					say(text.markFailed);
				}
			}
		}
	];
}
