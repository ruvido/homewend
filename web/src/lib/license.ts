// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// The library's plan as the window reads it (docs/license.md).
import type { License, Phone, Price } from './api.js';
import { dayIn } from './format.js';

/** Whether plans are sold. The one switch: false, the window never asks for
 *  the plans, whatever the server lists, and nothing offers to buy or renew. */
export const ON_SALE: boolean = false;

/** The days left until expires, rounded up: a plan still running shows at
 *  least 1, as the phone says its trial's (docs/license.md). */
export function daysLeft(expires: number, now = Date.now() / 1000): number {
	return Math.max(1, Math.ceil((expires - now) / 86_400));
}

/** The day of a plan's Unix time, as the window writes days. */
export const dayOf = (unix: number) => dayIn(new Date(unix * 1000), new Date());

/** The link the kit's PDF carries its words in, for Restore to read them back. */
export const kitLink = (words: string[]) => `homewend-kit:${words.join('-')}`;

/** The 12 words of a Recovery Kit's PDF, or null for another file. Chromium
 *  writes a link's target as a plain PDF string, "/URI (homewend-kit:…)". */
export function kitWords(pdf: ArrayBuffer): string[] | null {
	const m = new TextDecoder('latin1').decode(pdf).match(/\/URI \(homewend-kit:([a-z]+(?:-[a-z]+){11})\)/);
	return m ? m[1].split('-') : null;
}

/** The plan row's button: Buy with no plan, a trial or the beta (LC1f), Renew
 *  a plan ended, Manage… a plan the seller has a page for (LC1d), else none.
 *  Nothing on sale, nothing to buy or renew. */
export function planAction(l: License | null, onSale: boolean): 'buy' | 'renew' | 'manage' | null {
	if (!l) return null;
	if (!onSale) return l.state !== 'expired' && l.manage ? 'manage' : null;
	if (l.plan === 'none' || l.plan === 'trial' || l.plan === 'beta') return 'buy';
	if (l.state === 'expired') return 'renew';
	return l.manage ? 'manage' : null;
}

/** LC5b: the phone holding each other person's seat than waiting's, the
 *  one with a permit paired last, and how many of them must be unpaired for
 *  its person to have one of seats: the people past the plan's seats, its
 *  own person counted. */
export function makeRoom(phones: Phone[], waiting: Phone, seats: number) {
	const seated = new Map<string, Phone>();
	for (const p of phones) {
		const held = seated.get(p.profile);
		if (p.permit && p.profile !== waiting.profile && (!held || p.paired > held.paired)) seated.set(p.profile, p);
	}
	const others = phones.filter((p) => seated.get(p.profile) === p);
	return { others, go: Math.max(1, others.length - seats + 1) };
}

/** A price in its currency, as the window writes numbers; amount, its full
 *  price for one. */
export const priceOf = (p: Price, amount = p.price) =>
	new Intl.NumberFormat('en', { style: 'currency', currency: p.currency }).format(Number(amount));

// How much less price is than full, in whole percent rounded down (never
// more than it is); null when it is not less.
function saves(full: number, price: number): number | null {
	const pct = Math.floor((100 * (full - price)) / full);
	return pct > 0 ? pct : null;
}

/** How much less an offer costs than its full price; null with no full price. */
export const offerSaves = (p: Price): number | null => (p.was ? saves(Number(p.was), Number(p.price)) : null);

/** How much less a year costs paid yearly than monthly; null without both prices. */
export function yearlySaves(prices: Price[]): number | null {
	const m = prices.find((p) => p.plan === 'monthly');
	const y = prices.find((p) => p.plan === 'yearly');
	if (!m || !y || m.currency !== y.currency) return null;
	return saves(12 * Number(m.price), Number(y.price));
}
