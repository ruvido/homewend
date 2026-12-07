// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { runnerImport } from 'vite';

const lib = fileURLToPath(new URL('../src/lib', import.meta.url));
const { module } = await runnerImport('/src/lib/library.ts', { configFile: false, resolve: { alias: { '#lib': lib } } });
const { albumGroups } = module;

const account = (id) => ({ id, email: id, name: id, index: 0 });
const album = (id, owner) => ({ id, account: owner, name: id, folder: owner ? id : '', count: 1 });

test('the albums of no account come first, with no header, in their order', () => {
	const groups = albumGroups([album('trip', 'a'), album('sea', ''), album('kids', 'b'), album('lake', '')], [account('a'), account('b'), account('c')]);
	assert.deepEqual(
		groups.map((g) => [g.account?.id ?? null, g.albums.map((al) => al.id)]),
		[[null, ['sea', 'lake']], ['a', ['trip']], ['b', ['kids']]]
	);
});

test('with no account, one group', () => {
	assert.deepEqual(albumGroups([album('sea', '')], []).map((g) => g.account), [null]);
	assert.deepEqual(albumGroups([], [account('a')]), []);
});
