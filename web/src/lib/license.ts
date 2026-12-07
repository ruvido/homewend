// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// The library's plan as the window reads it (docs/license.md).
import type { License } from './api.js';

/** The days left until expires, rounded up: a plan still running shows at
 *  least 1, as the phone says its trial's (docs/license.md). */
export function daysLeft(expires: number, now = Date.now() / 1000): number {
	return Math.max(1, Math.ceil((expires - now) / 86_400));
}

/** Bought and standing: it gives seats. */
export const paid = (l: License) => l.plan !== 'none' && l.plan !== 'trial' && (l.state === 'active' || l.state === 'grace');

/** The link the kit's PDF carries its words in, for Restore to read them back. */
export const kitLink = (words: string[]) => `homewend-kit:${words.join('-')}`;

/** The 12 words of a Recovery Kit's PDF, or null for another file. Chromium
 *  writes a link's target as a plain PDF string, "/URI (homewend-kit:…)". */
export function kitWords(pdf: ArrayBuffer): string[] | null {
	const m = new TextDecoder('latin1').decode(pdf).match(/\/URI \(homewend-kit:([a-z]+(?:-[a-z]+){11})\)/);
	return m ? m[1].split('-') : null;
}
