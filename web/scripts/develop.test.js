// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runnerImport } from 'vite';

const { module } = await runnerImport('/src/lib/develop.ts', { configFile: false });
const { readEdit, writeEdit, frameOf, fits, fitted, shaped, dragged, turnedLeft, flipped, tools, gain } = module;

// docs/edit.md, "Crop": X' = m0 X + m1 Y + m2, Y' = m3 X + m4 Y + m5, and the output's size.
test('the frame lands where edit.md says', () => {
	const rows = [
		[[3, false, 0, 0, 0, 1, 1], [400, 300], [0, 1, 0, -1, 0, 400], [300, 400]],
		[[1, false, 0, 0.125, 0, 0.75, 0.5], [128, 128], [0, -1, 96, 1, 0, -32], [96, 64]],
		[[0, false, 30, 0.1, -0.1, 0.4, 0.4], [400, 300], [0.9659, -0.2588, -120.7639, 0.2588, 0.9659, -118.0277], [160, 120]],
		[[1, true, 14, 0.05, -0.03, 0.5, 0.625], [128, 128], [0.1219, -0.9925, 80.903, -0.9925, -0.1219, 114.354], [64, 80]],
		[[3, true, -5, 0.1, -0.2, 0.5, 0.6], [4000, 3000], [0.0436, 0.999, -1100.6301, 0.999, -0.0436, 79.657], [1500, 2400]]
	];
	for (const [[turns, flip, angle, x, y, w, h], [W, H], want, size] of rows) {
		const f = frameOf({ turns, flip, angle, x, y, w, h, shape: 'Free' }, W, H);
		const [m0, m1, m3, m4] = f.m;
		// The photo's middle in S is 0: X' = m·(X − middle) − centre + the frame's half.
		const m2 = f.fw / 2 - f.centre[0] - (m0 * W) / 2 - (m1 * H) / 2;
		const m5 = f.fh / 2 - f.centre[1] - (m3 * W) / 2 - (m4 * H) / 2;
		const got = [m0, m1, m2, m3, m4, m5];
		got.forEach((v, i) => assert.ok(Math.abs(v - want[i]) < 1e-3, `${turns},${flip},${angle}: m${i} ${v}, want ${want[i]}`));
		assert.deepEqual([f.w, f.h], size);
	}
});

test('an edit reads and writes back; none is null; a computer turn is kept', () => {
	const value = { adjust: { Exposure: 12, Warmth: -8 }, tools: 2, crop: { turns: 1, flip: false, angle: 14, x: 0.05, y: -0.03, w: 0.5, h: 0.625, shape: 'Free' } };
	assert.deepEqual(JSON.parse(writeEdit(readEdit(value))), JSON.parse(JSON.stringify({ ...value, crop: { ...value.crop, x: Math.fround(0.05), y: Math.fround(-0.03), w: 0.5, h: 0.625 } })));
	assert.equal(writeEdit(readEdit(null)), null);
	assert.equal(writeEdit(readEdit({ adjust: { Exposure: 0 }, tools: 2 })), null);
	// Opened on a photo turned once anticlockwise: it starts turned, and stays so.
	const turned = readEdit(null, 1);
	assert.equal(turned.crop.turns, 3);
	// Only the computer's turn: no edit, the turn drawn as before.
	assert.equal(writeEdit(turned, 1), null);
	assert.equal(JSON.parse(writeEdit({ ...turned, adjust: { Exposure: 5 } }, 1)).crop.turns, 3);
	// Turned back by hand: the crop that changes nothing says which way up it is.
	const left = (e) => ({ ...e, crop: turnedLeft(e.crop) });
	assert.deepEqual(JSON.parse(writeEdit(left(turned), 1)).crop, { turns: 2, flip: false, angle: 0, x: 0, y: 0, w: 1, h: 1, shape: 'Free' });
	assert.equal(JSON.parse(writeEdit(left(left(left(turned))), 1)).crop.turns, 0);
	assert.equal(writeEdit(left(left(left(turned)))), null);
});

test('the frame stays on the photo: tilted, shaped, dragged past an edge', () => {
	const W = 4000, H = 3000;
	const whole = readEdit(null).crop;
	const tilted = fitted({ ...whole, angle: 20 }, W, H);
	assert.ok(fits(tilted, W, H) && tilted.w < 1);
	const square = shaped(whole, 'Square', W, H);
	const f = frameOf(square, W, H);
	assert.ok(Math.abs(f.fw / f.fh - 1) < 1e-6 && fits(square, W, H));
	// Asked again, a 4:5 stands up or lies down.
	const tall = shaped(whole, 'FourFive', W, H), wide = shaped(tall, 'FourFive', W, H);
	assert.ok(frameOf(tall, W, H).fw > frameOf(tall, W, H).fh !== frameOf(wide, W, H).fw > frameOf(wide, W, H).fh);
	const small = { ...whole, w: 0.5, h: 0.5 };
	const moved = dragged(small, W, H, 0, 0, [10000, 0]);
	assert.ok(fits(moved, W, H) && Math.abs(moved.x - 0.25) < 1e-3);
	const grown = dragged(small, W, H, 1, 1, [500, 300]);
	assert.ok(grown.w > 0.5 && grown.h > 0.5 && fits(grown, W, H));
	// Flipped twice it is as it was.
	assert.deepEqual(flipped(flipped({ ...tilted, turns: 1 })), { ...tilted, turns: 1 });
});

test('Tint and Sharpen are read, held to their ranges and written back', () => {
	const e = readEdit({ adjust: { Tint: -40, Sharpen: 60 }, tools: 2 });
	assert.deepEqual(JSON.parse(writeEdit(e)).adjust, { Tint: -40, Sharpen: 60 });
	assert.deepEqual(readEdit({ adjust: { Tint: -300, Sharpen: -20 }, tools: 2 }).adjust, { Tint: -100 });
});

// docs/edit.md, a: Tint moves green alone, and the light stays where it was.
test('Tint +100 lowers green on a grey and keeps its light', () => {
	const enc = (l) => (l <= 0.0031308 ? 12.92 * l : 1.055 * Math.pow(l, 1 / 2.4) - 0.055);
	const lin = (c) => (c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4));
	const of117 = (n) => gain(tools.map((t) => (t === 'Tint' ? n : 0))).map((k) => Math.round(255 * enc(lin(117 / 255) * k)));
	for (const n of [-1, -0.5, 0.5, 1]) {
		const o = of117(n);
		assert.ok(Math.abs(0.2126 * o[0] + 0.7152 * o[1] + 0.0722 * o[2] - 117) <= 2, `${n}: ${o}`);
		assert.ok(o[0] === o[2] && (n > 0 ? o[1] < o[0] : o[1] > o[0]), `${n}: ${o}`);
	}
	// edit.md's Tint 100 of 117 grey, as the engine draws it.
	assert.deepEqual(of117(1), [130, 111, 130]);
});
