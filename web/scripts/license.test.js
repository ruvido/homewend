// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runnerImport } from 'vite';

const { module } = await runnerImport('/src/lib/license.ts', { configFile: false });

const words = 'orbit maple cradle velvet harbor tunnel silent garden frost pepper ladder cousin'.split(' ');
const pdf = (s) => new TextEncoder().encode(s).buffer;

test('a kit PDF gives back the words its link carries, another PDF none', () => {
	// As Chromium writes a link: a plain string in the page's annotation.
	const kit = pdf(`%PDF-1.4\n<</Type /Annot /Subtype /Link /A <</S /URI\n/URI (${module.kitLink(words)})>>>>\n%%EOF`);
	assert.deepEqual(module.kitWords(kit), words);
	assert.equal(module.kitWords(pdf('%PDF-1.4\n<</URI (https://example.com)>>\n%%EOF')), null);
	assert.equal(module.kitWords(pdf(`<</URI (${module.kitLink(words.slice(0, 11))})>>`)), null);
});

test('days left are rounded up, at least one while the plan runs', () => {
	const now = 1_000_000;
	assert.equal(module.daysLeft(now + 7 * 86_400, now), 7);
	assert.equal(module.daysLeft(now + 6 * 86_400 + 1, now), 7);
	assert.equal(module.daysLeft(now + 60, now), 1);
});

test('only a plan bought and standing is paid', () => {
	const l = (plan, state) => ({ plan, state, expires: null, seats: 1, phones: [] });
	assert.ok(module.paid(l('yearly', 'grace')));
	assert.ok(!module.paid(l('yearly', 'expired')));
	assert.ok(!module.paid(l('trial', 'active')));
});
