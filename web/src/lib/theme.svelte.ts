// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import { getSettings, putSettings, type Theme } from './api.js';
import { app } from './app.svelte.js';

// What the desktop shell offers the page (electron/preload.js); absent in a
// browser.
declare global {
	interface Window {
		shell?: {
			setTheme(theme: Theme): void;
			chooseFolder(start?: string): Promise<string>;
			chooseZips(): Promise<string[]>;
			/** The page as print draws it, saved where the person chooses; false when not saved. */
			savePdf(name: string): Promise<boolean>;
			showInFolder(path: string): void;
			dragFile(path: string): void;
			/** Where on disk a file dropped on the window is. */
			pathOfFile(file: File): string;
			/** The files at the engine's path urls on the system's clipboard, with
			 *  the engine's picture when given; false when none could be. */
			copyFiles(files: string[], picture?: string): Promise<boolean>;
			openFolder(path: string): void;
			onToggleSidebar(fn: () => void): void;
			notify(title: string, body: string): void;
			keepAwake(on: boolean): void;
			closeWindow(): void;
			onUpdate(fn: (version: string) => void): void;
			onUpdateFailed(fn: () => void): void;
			announceUpdate(version: string, title: string, body: string): void;
			installUpdate(): void;
		};
	}
}

export const theme = $state<{ value: Theme }>({ value: 'system' });

// apply shows the theme: data-theme for the page's colours, and the shell's
// own setting so the window's buttons and background follow.
function apply(t: Theme) {
	theme.value = t;
	if (t === 'system') delete document.documentElement.dataset.theme;
	else document.documentElement.dataset.theme = t;
	window.shell?.setTheme(t);
}

export async function loadTheme() {
	const s = await getSettings();
	apply(s.theme ?? 'system');
}

export async function setTheme(t: Theme) {
	apply(t);
	app.settings = await putSettings({ theme: t });
}
