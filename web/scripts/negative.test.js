// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { runnerImport } from 'vite';

const lib = fileURLToPath(new URL('../src/lib', import.meta.url));
const { module } = await runnerImport('/src/lib/api.ts', { configFile: false, resolve: { alias: { '#lib': lib } } });
const { isNegative, pictureOf } = module;

test('Convert negative is offered on a film negative, or one printed already', () => {
	// The engine says which files it prints (a scanner's TIFF, a RAW where its helper is).
	assert.ok(isNegative({ film: true }));
	assert.ok(isNegative({ positive: 'f' }));
	assert.ok(!isNegative({}));
	// A selection with one photo among negatives is not offered it.
	assert.ok(![{ film: true }, {}].every(isNegative));
});

test('a printed negative is asked by its print', () => {
	const p = { hash: 'h', profile: 'ron' };
	assert.equal(pictureOf(p), '/api/thumb/h?profile=ron');
	assert.equal(pictureOf({ ...p, edit: 'e', positive: 'f' }, 'preview'), '/api/preview/h?profile=ron&edit=e&positive=f');
});
