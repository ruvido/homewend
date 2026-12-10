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
