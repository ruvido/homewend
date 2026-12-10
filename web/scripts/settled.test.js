// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runnerImport } from 'vite';

const { module } = await runnerImport('/src/lib/settled.ts', { configFile: false });
const { throttled } = module;

test('throttled runs at once, then once at the end of the wait, then rests', (t) => {
	t.mock.timers.enable({ apis: ['setTimeout', 'Date'] });
	let runs = 0;
	const call = throttled(() => runs++, 5000);
	call();
	assert.equal(runs, 1);
	call();
	call();
	t.mock.timers.tick(4999);
	assert.equal(runs, 1);
	t.mock.timers.tick(1);
	assert.equal(runs, 2);
	t.mock.timers.tick(20000);
	assert.equal(runs, 2);
	call();
	assert.equal(runs, 3);
});

test('stop drops the call kept for the end of the wait', (t) => {
	t.mock.timers.enable({ apis: ['setTimeout', 'Date'] });
	let runs = 0;
	const call = throttled(() => runs++, 5000);
	call();
	call();
	call.stop();
	t.mock.timers.tick(10000);
	assert.equal(runs, 1);
});
