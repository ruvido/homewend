// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import { getLicense, getPlans, type License, type Price } from './api.js';

/** The library's license as last read; unreached when the server did not
 *  answer; prices, the plans on sale now: none, and nothing offers to buy. */
export const plan = $state<{ license: License | null; unreached: boolean; prices: Price[] }>({ license: null, unreached: false, prices: [] });

export async function lookLicense() {
	getPlans().then((p) => (plan.prices = p.plans ?? []), () => {});
	try {
		plan.license = await getLicense();
		plan.unreached = false;
	} catch {
		plan.unreached = true;
	}
}
