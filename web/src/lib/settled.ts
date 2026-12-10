// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

/** fn, run with the last arguments once the calls pause: what is typed is
 *  acted on when the typing stops, not at every key. */
export function settled<A extends unknown[]>(fn: (...a: A) => void, ms = 200): (...a: A) => void {
	let t: ReturnType<typeof setTimeout> | undefined;
	return (...a) => {
		clearTimeout(t);
		t = setTimeout(() => fn(...a), ms);
	};
}

/** fn, run at once and then at most once every ms, a call in the wait kept
 *  for its end: a stream of changes is shown without a read for each.
 *  stop drops the one kept. */
export function throttled(fn: () => void, ms: number) {
	let last = -Infinity;
	let t: ReturnType<typeof setTimeout> | undefined;
	const run = () => {
		t = undefined;
		last = Date.now();
		fn();
	};
	const call = () => {
		if (t !== undefined) return;
		const wait = last + ms - Date.now();
		if (wait <= 0) run();
		else t = setTimeout(run, wait);
	};
	call.stop = () => clearTimeout(t);
	return call;
}
