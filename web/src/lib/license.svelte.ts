// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import { getLicense, getPlans, type License, type Price } from './api.js';
import { ON_SALE } from './license.js';

/** The library's license as last read; unreached when the server did not
 *  answer; prices, the plans on sale now: none (ON_SALE), and nothing offers
 *  to buy. */
export const plan = $state<{ license: License | null; unreached: boolean; prices: Price[] }>({ license: null, unreached: false, prices: [] });

/** Whether there is a plan to buy now. */
export const onSale = () => plan.prices.length > 0;

export async function lookLicense() {
	if (ON_SALE) getPlans().then((p) => (plan.prices = p.plans ?? []), () => {});
	try {
		plan.license = await getLicense();
		plan.unreached = false;
	} catch {
		plan.unreached = true;
	}
}
