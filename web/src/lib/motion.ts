// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Svelte's transitions, timed by the design system's motion tokens
// (tokens.json, "motion"): the CSS and the JS move alike. Pages change at
// once; these are for a block coming or going, a dialog, a cross-fade.
import { cubicOut } from 'svelte/easing';
import { fade, scale, slide, type TransitionConfig } from 'svelte/transition';

// Read once each: every tile selected by Ctrl+A asks.
const tokens = new Map<string, string>();
function token(name: string): string {
	let v = tokens.get(name);
	if (!v && typeof document !== 'undefined') {
		v = getComputedStyle(document.documentElement).getPropertyValue(`--${name}`).trim();
		tokens.set(name, v);
	}
	return v ?? '';
}

/** A size token in px, for what is laid out in code as the CSS draws it. */
export const px = (name: string) => parseFloat(token(name));

// Nothing moves under reduced motion, as the CSS says in app.css.
const still = () => typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches;

/** A duration token in ms, 0 under reduced motion. The build writes 200ms as .2s. */
export const ms = (name: 'motion-fast' | 'motion-base' | 'motion-ambient') => {
	const d = token(name);
	return still() ? 0 : (parseFloat(d) || 0) * (d.endsWith('ms') ? 1 : 1000);
};

/** A cubic-bezier token as an easing function: the curve the CSS uses. */
export function curve(name: 'ease-out' | 'ease-in'): (t: number) => number {
	const [x1, y1, x2, y2] = (token(name).match(/-?[\d.]+/g) ?? []).map(Number);
	if ([x1, y1, x2, y2].some((n) => n === undefined || isNaN(n))) return cubicOut;
	const at = (a: number, b: number, s: number) => 3 * a * s * (1 - s) ** 2 + 3 * b * s * s * (1 - s) + s ** 3;
	return (t) => {
		// The s whose x is t, by bisection: monotonic in x, a dozen steps are enough.
		let lo = 0, hi = 1, s = t;
		for (let i = 0; i < 12; i++) {
			s = (lo + hi) / 2;
			if (at(x1, x2, s) < t) lo = s;
			else hi = s;
		}
		return at(y1, y2, s);
	};
}

// Coming: the base duration, settling. Leaving: shorter, accelerating.
const timing = (leaving: boolean) =>
	leaving ? { duration: ms('motion-fast'), easing: curve('ease-in') } : { duration: ms('motion-base'), easing: curve('ease-out') };

function opening(node: Element, leaving: boolean, axis: 'x' | 'y'): TransitionConfig {
	const opts = timing(leaving);
	const open = slide(node, { ...opts, axis });
	return { ...opts, css: (t, u) => `${open.css?.(t, u) ?? ''}; opacity: ${t}` };
}

/** A block coming or going: it opens in height as it fades, and what is
 *  below moves with it. Leaving is shorter. Use as in:reveal and
 *  out:reveal={{ leaving: true }}; still, it comes at once. */
export const reveal = (node: Element, { leaving = false, still = false } = {}): TransitionConfig => (still ? {} : opening(node, leaving, 'y'));

/** A panel at the side: it opens in width as it fades, and what is beside
 *  it gives way. */
export const pane = (node: Element, { leaving = false } = {}) => opening(node, leaving, 'x');

/** One content giving way to another in the same place. */
export const swap = (node: Element, { leaving = false } = {}) => fade(node, timing(leaving));

/** A dialog's panel: fades and grows to its size from a little smaller; a
 *  menu, fast, from where it was asked; still, at once. */
export const pop = (node: Element, { leaving = false, fast = false, still = false } = {}): TransitionConfig =>
	still ? {} : scale(node, { start: 0.96, ...timing(leaving), ...(fast && { duration: ms('motion-fast') }) });

/** A thing sliding to its new place from dx, dy away, as a grid closes up
 *  (FLIP, where animate:flip cannot reach: a tile changing rows). */
export function glide(node: Element, dx: number, dy: number) {
	const duration = ms('motion-base');
	if (duration && (dx || dy)) node.animate([{ translate: `${dx}px ${dy}px` }, { translate: '0 0' }], { duration, easing: token('ease-out') });
}

/** A list's rows moving to their new places (animate:flip). */
export const moving = () => timing(false);

/** A bar rising from the bottom edge as it shows, sinking as it goes. */
export const rise = (_: Element, { leaving = false } = {}): TransitionConfig => ({
	...timing(leaving),
	css: (t) => `translate: 0 ${(1 - t) * 100}%; opacity: ${t}`
});

/** A panel's content giving way to another's, quickly. */
export const blend = (node: Element) => fade(node, { duration: ms('motion-fast') });
