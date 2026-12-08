// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// What the page asks of the window: the theme to draw its own buttons in, the
// system's folder picker, the file manager, a dropped file's path, the
// clipboard, a page saved as a PDF, and the app's updates.
const { contextBridge, ipcRenderer, webUtils } = require('electron');

contextBridge.exposeInMainWorld('shell', {
	setTheme: (theme) => ipcRenderer.send('theme', theme),
	chooseFolder: (start) => ipcRenderer.invoke('choose-folder', start),
	chooseZips: () => ipcRenderer.invoke('choose-zips'),
	savePdf: (name) => ipcRenderer.invoke('save-pdf', name),
	showInFolder: (path) => ipcRenderer.send('show-in-folder', path),
	dragFile: (path) => ipcRenderer.send('drag-file', path),
	pathOfFile: (file) => webUtils.getPathForFile(file),
	copyFiles: (files, picture) => ipcRenderer.invoke('copy-files', files, picture),
	openFolder: (path) => ipcRenderer.send('open-folder', path),
	onToggleSidebar: (fn) => ipcRenderer.on('toggle-sidebar', () => fn()),
	notify: (title, body) => ipcRenderer.send('notify', title, body),
	keepAwake: (on) => ipcRenderer.send('keep-awake', on),
	closeWindow: () => ipcRenderer.send('close-window'),
	onUpdate: (fn) => {
		ipcRenderer.on('update-available', (_event, version) => fn(version));
		ipcRenderer.send('update-listen');
	},
	announceUpdate: (version, title, body) => ipcRenderer.send('announce-update', version, title, body),
	installUpdate: () => ipcRenderer.send('install-update'),
	onUpdateFailed: (fn) => ipcRenderer.on('update-failed', () => fn())
});
