// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { svelte } from '@sveltejs/vite-plugin-svelte';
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

const license = (plan, state, manage = null) => ({ plan, state, expires: null, seats: 1, phones: [], manage });

test('the plan row offers Manage… only when the seller has a page for the plan', () => {
	assert.equal(module.planAction(license('yearly', 'active', 'https://seller.example/manage'), true), 'manage');
	assert.equal(module.planAction(license('yearly', 'active'), true), null);
	assert.equal(module.planAction(license('lifetime', 'active'), true), null);
	assert.equal(module.planAction(license('trial', 'active'), true), 'buy');
	assert.equal(module.planAction(license('none', 'none'), true), 'buy');
	assert.equal(module.planAction(license('beta', 'active'), true), 'buy');
	assert.equal(module.planAction(license('monthly', 'expired', 'https://seller.example/manage'), true), 'renew');
	assert.equal(module.planAction(null, true), null);
	// Nothing on sale: no Buy or Renew, and a plan's own page still opens.
	assert.equal(module.planAction(license('beta', 'active'), false), null);
	assert.equal(module.planAction(license('monthly', 'expired', 'https://seller.example/manage'), false), null);
	assert.equal(module.planAction(license('yearly', 'active', 'https://seller.example/manage'), false), 'manage');
});

test('the switch decides whether plans are on sale, not what the server lists', async () => {
	const { module: read } = await runnerImport('/src/lib/license.svelte.ts', { configFile: false, plugins: [svelte({ configFile: false })] });
	const listed = [{ plan: 'lifetime', price: '99.99', currency: 'EUR' }];
	const asked = [];
	const real = globalThis.fetch;
	globalThis.fetch = async (url) => {
		asked.push(String(url));
		return Response.json(String(url).endsWith('/plans') ? { plans: listed } : license('beta', 'active'));
	};
	try {
		await read.lookLicense();
		await new Promise((r) => setTimeout(r));
	} finally {
		globalThis.fetch = real;
	}
	assert.equal(read.plan.license.plan, 'beta');
	assert.equal(asked.includes('/api/license/plans'), module.ON_SALE);
	assert.deepEqual(read.plan.prices, module.ON_SALE ? listed : []);
});

test('prices are written in their currency, and the yearly saving from them', () => {
	const prices = [
		{ plan: 'monthly', price: '4.99', currency: 'EUR' },
		{ plan: 'yearly', price: '49.99', currency: 'EUR' }
	];
	assert.equal(module.priceOf(prices[0]), '€4.99');
	assert.equal(module.priceOf({ plan: 'lifetime', price: '99', currency: 'USD' }), '$99.00');
	assert.equal(module.yearlySaves(prices), 16);
	// No answer, no prices: nothing saved is claimed.
	assert.equal(module.yearlySaves([]), null);
	assert.equal(module.yearlySaves([prices[0], { ...prices[1], currency: 'USD' }]), null);
});

test('an offer saves what its full price says, rounded down; none without one', () => {
	const lifetime = { plan: 'lifetime', price: '99.99', currency: 'EUR', was: '149.99' };
	assert.equal(module.offerSaves(lifetime), 33);
	assert.equal(module.priceOf(lifetime, lifetime.was), '€149.99');
	assert.equal(module.offerSaves({ ...lifetime, was: undefined }), null);
	assert.equal(module.offerSaves({ ...lifetime, was: '99.99' }), null);
});

test('savings are not a point low from rounding', () => {
	assert.equal(module.offerSaves({ plan: 'lifetime', price: '90', currency: 'EUR', was: '100' }), 10);
});

test('LC5b: the phones to unpair are those with another person\'s seat, as many as the people past the plan', () => {
	const phone = (id, profile, permit = 'hw1', paired = '2026-12-01T10:00:00Z') => ({ id, profile, permit, name: id, paired, photos: 0 });
	const waiting = phone('new', 'ron', null);
	// A beta of 4 become Lifetime: ron's old phone stays, luca's and mia's go.
	const phones = [phone('old', 'ron'), phone('l', 'luca'), phone('m', 'mia'), phone('m2', 'mia', null), waiting];
	const { others, go } = module.makeRoom(phones, waiting, 1);
	assert.deepEqual(others.map((p) => p.id), ['l', 'm']);
	assert.equal(go, 2);
	assert.equal(module.makeRoom(phones, waiting, 4).go, 1);
	// Luca's older phone still holds a permit, but his seat is the newer one's.
	const older = [phone('l0', 'luca', 'hw1', '2026-11-01T10:00:00Z'), ...phones];
	assert.deepEqual(module.makeRoom(older, waiting, 1).others.map((p) => p.id), ['l', 'm']);
});
