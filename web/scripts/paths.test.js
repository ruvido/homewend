// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { test } from 'node:test';

const { cookieOf, pathsAsk, pathsIn } = createRequire(import.meta.url)('../../electron/paths.js');

const engine = 'http://127.0.0.1:4100/?t=TOKEN';

test('the photos copied are one ask, with the engine cookie', () => {
	const asked = pathsAsk(engine, ['http://127.0.0.1:4100/api/path/ab%2Fc?profile=sam', 'http://127.0.0.1:4100/api/path/def'], 'http://127.0.0.1:4100/api/preview/ab');
	assert.equal(asked.url.href, 'http://127.0.0.1:4100/api/paths');
	assert.equal(asked.init.method, 'POST');
	assert.deepEqual(asked.init.headers, { 'Content-Type': 'application/json', Cookie: 'homewend=TOKEN' });
	assert.deepEqual(JSON.parse(asked.init.body), [
		{ hash: 'ab/c', profile: 'sam' },
		{ hash: 'def', profile: '' }
	]);
	assert.deepEqual(cookieOf(engine), { Cookie: 'homewend=TOKEN' });
});

test('anything not the engine is refused', () => {
	assert.equal(pathsAsk(engine, 'http://127.0.0.1:4100/api/path/a'), null);
	assert.equal(pathsAsk(engine, ['http://127.0.0.1:9999/api/path/a']), null);
	assert.equal(pathsAsk(engine, ['http://127.0.0.1:4100/api/thumb/a']), null);
	assert.equal(pathsAsk(engine, ['not a url']), null);
	assert.equal(pathsAsk(engine, ['http://127.0.0.1:4100/api/path/a'], 'http://127.0.0.1:4100/api/path/a'), null);
	assert.equal(pathsAsk(engine, ['http://127.0.0.1:4100/api/path/a'], 'http://example.com/api/preview/a'), null);
});

test("the answer's paths, or nothing when it is not one", () => {
	assert.deepEqual(pathsIn({ paths: ['/a.jpg', ''] }), ['/a.jpg', '']);
	assert.equal(pathsIn({ paths: null }), undefined);
	assert.equal(pathsIn(null), undefined);
	assert.equal(pathsIn({}), undefined);
});
