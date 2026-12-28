// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// An account's photos on Google, counted by year: read, asked for once if
// there is none or the engine says it is old (the old one shown meanwhile),
// and looked at every second while the count runs. One that failed is asked for
// again when the page opens again.
import { countYears, getYears, type YearCounts } from './api.js';

export class Years {
	counts = $state<YearCounts | null>(null);

	/** The years, newest first, once counted. */
	get counted() {
		return this.counts?.years?.length ? this.counts.years : null;
	}
	/** Not known yet, and being counted. */
	get finding() {
		return !this.counted && (!this.counts || this.counts.counting);
	}
	itemsOf(y: number) {
		return this.counted?.find((c) => c.year === y)?.items;
	}

	/** Called while a component is created: it follows account(). */
	constructor(account: () => string) {
		$effect(() => {
			const a = account();
			if (!a) return;
			this.counts = null;
			let asked = false;
			let stop = false;
			const look = async (): Promise<void> => {
				try {
					const c = await getYears(a);
					if (stop) return;
					if ((!c.years || c.stale) && !c.counting && !asked) {
						asked = true;
						if (c.years) this.counts = c;
						await countYears(a).catch(() => {});
						return look();
					}
					this.counts = c;
				} catch (e) {
					// No count: every year is offered.
					if (!stop) this.counts = { counting: false, error: String(e) };
				}
			};
			look();
			const t = setInterval(() => {
				if (this.counts?.counting) look();
			}, 1000);
			return () => {
				stop = true;
				clearInterval(t);
			};
		});
	}
}
