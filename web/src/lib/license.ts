// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// The library's plan as the window reads it (docs/license.md).
import type { License, Price } from './api.js';

/** The days left until expires, rounded up: a plan still running shows at
 *  least 1, as the phone says its trial's (docs/license.md). */
export function daysLeft(expires: number, now = Date.now() / 1000): number {
	return Math.max(1, Math.ceil((expires - now) / 86_400));
}

/** The link the kit's PDF carries its words in, for Restore to read them back. */
export const kitLink = (words: string[]) => `homewend-kit:${words.join('-')}`;

/** The 12 words of a Recovery Kit's PDF, or null for another file. Chromium
 *  writes a link's target as a plain PDF string, "/URI (homewend-kit:…)". */
export function kitWords(pdf: ArrayBuffer): string[] | null {
	const m = new TextDecoder('latin1').decode(pdf).match(/\/URI \(homewend-kit:([a-z]+(?:-[a-z]+){11})\)/);
	return m ? m[1].split('-') : null;
}

/** The plan row's button: Buy with no plan or a trial, Renew a plan ended,
 *  Manage… a plan the seller has a page for (LC1d), else none. */
export function planAction(l: License | null): 'buy' | 'renew' | 'manage' | null {
	if (!l) return null;
	if (l.plan === 'none' || l.plan === 'trial') return 'buy';
	if (l.state === 'expired') return 'renew';
	return l.manage ? 'manage' : null;
}

/** A price in its currency, as the window writes numbers. */
export const priceOf = (p: Price) => new Intl.NumberFormat('en', { style: 'currency', currency: p.currency }).format(Number(p.price));

/** How much less a year costs paid yearly than monthly, in whole percent
 *  rounded down (never more than it is); null without both prices. */
export function yearlySaves(prices: Price[]): number | null {
	const m = prices.find((p) => p.plan === 'monthly');
	const y = prices.find((p) => p.plan === 'yearly');
	if (!m || !y || m.currency !== y.currency) return null;
	const pct = Math.floor((1 - Number(y.price) / (12 * Number(m.price))) * 100);
	return pct > 0 ? pct : null;
}
