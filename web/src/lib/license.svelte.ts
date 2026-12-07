// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import { getLicense, type License } from './api.js';

/** The library's license as last read; unreached when the server did not answer. */
export const plan = $state<{ license: License | null; unreached: boolean }>({ license: null, unreached: false });

export async function lookLicense() {
	try {
		plan.license = await getLicense();
		plan.unreached = false;
	} catch {
		plan.unreached = true;
	}
}
