// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// How often a picture that did not load is asked again: 1, 2, 4 and 8 s later.
const RETRIES = 4;

/** A picture's failed load, a request dropped or the engine busy for a
 *  moment, asked again, later each time, while it is still on the page:
 *  else its tile stays empty. */
export function askAgain(e: Event) {
	const img = e.target as HTMLImageElement;
	const src = img.src;
	// Counted for this picture: another src starts again.
	const tries = img.dataset.src === src ? Number(img.dataset.tries) : 0;
	if (tries >= RETRIES) return;
	img.dataset.src = src;
	img.dataset.tries = String(tries + 1);
	setTimeout(() => img.isConnected && img.src === src && (img.src = src), 1000 * 2 ** tries);
}
