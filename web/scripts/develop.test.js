// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runnerImport } from 'vite';

const { module } = await runnerImport('/src/lib/develop.ts', { configFile: false });
const { readEdit, writeEdit, frameOf, fits, fitted, shaped, dragged, turnedLeft, flipped, tools, gain, sharpness, lin, enc, baseOf, curveTable, curvesBetween, same, straight } = module;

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

const settings = (text) => {
	const v = tools.map(() => 0);
	for (const s of text.split(', ')) {
		const [name, n] = s.split(' ');
		v[tools.indexOf(name)] = Number(n) / 100;
	}
	return v;
};
const byte = (e) => Math.min(Math.max(Math.trunc(255 * e + 0.5), 0), 255);
const light = ([r, g, b]) => 0.2126 * r + 0.7152 * g + 0.0722 * b;

// docs/edit.md, "Colours": the Tint rows, by step a alone (with no other tool, c leaves 0 to 1 as it is).
test('Tint draws the reference colours', () => {
	const inputs = '0,0,0 60,40,20 117,117,117 115,140,128 204,158,133 80,120,220 230,60,180 255,255,255';
	for (const [text, want] of [
		['Tint 100', '0,0,0 68,38,24 130,111,130 128,133,143 226,150,148 90,114,244 255,57,200 255,243,255'],
		['Tint -100', '0,0,0 52,42,17 104,122,104 102,146,113 182,164,118 70,125,196 205,63,160 227,255,227'],
		['Warmth 40, Tint 60', '0,0,0 68,38,19 131,113,113 129,135,124 228,152,129 90,116,214 255,58,175 255,246,248']
	]) {
		const g = gain(settings(text), 1);
		const got = inputs.split(' ').map((c) => c.split(',').map((x, i) => byte(Math.min(enc(lin(x / 255) * g[i]), 1))).join(','));
		got.forEach((c, i) => {
			const w = want.split(' ')[i].split(',').map(Number);
			assert.ok(c.split(',').every((x, ch) => Math.abs(x - w[ch]) <= 1), `${text}: ${c}, want ${w}`);
		});
	}
	// Up is magenta and the light stays: 117 grey at ±50 and ±100.
	for (const n of [-100, -50, 50, 100]) {
		const o = gain(settings(`Tint ${n}`), 1).map((k) => byte(enc(lin(117 / 255) * k)));
		assert.ok(Math.abs(light(o) - 117) <= 2 && o[0] === o[2] && (n > 0 ? o[1] < o[0] : o[1] > o[0]), `${n}: ${o}`);
	}
});

// docs/edit.md, "Sharpen": six px, grey 90 then 150, neighbours held at the edge.
test('Sharpen draws the reference step', () => {
	const row = [90, 90, 90, 150, 150, 150];
	for (const [n, want] of [[100, [90, 90, 68, 173, 150, 150]], [50, [90, 90, 79, 161, 150, 150]]]) {
		const k = sharpness(settings(`Sharpen ${n}`));
		const at = (x) => row[Math.min(Math.max(x, 0), row.length - 1)];
		const got = row.map((c, x) => byte((c + k * (c - (at(x - 1) + at(x + 1) + 2 * c) / 4)) / 255));
		got.forEach((c, x) => assert.ok(Math.abs(c - want[x]) <= 1, `Sharpen ${n}: ${got}, want ${want}`));
	}
});

// docs/edit.md, "Mix": Clarity's base of a picture of one colour, mix 0.5,0.5,0: A and B; the shader blends them by BlackWhite.
test("Clarity's base with a mix is the reference blend", () => {
	for (const [rgb, a, b] of [[[200, 40, 40], 74, 149], [[40, 80, 220], 82, 64]]) {
		const px = new Uint8ClampedArray(8 * 8 * 4).map((_, i) => (i % 4 === 3 ? 255 : rgb[i % 4]));
		const { bytes } = baseOf(px, 8, 8, [0.5, 0.5, 0]);
		assert.deepEqual([bytes[0], bytes[1]], [a, b], `${rgb}`);
		assert.equal(baseOf(px, 8, 8, undefined).bytes[1], a, 'no mix: B is A');
	}
});

// docs/edit.md, "Test vectors", "Curves": the engine's test has the same.
test('a curve is the reference table', () => {
	const at = [0, 20, 40, 60, 80, 100, 128, 150, 180, 230, 255];
	for (const [points, want] of [
		[[[0, 0], [69, 51], [184, 209], [255, 255]], [0, 12.602, 26.404, 42.606, 62.971, 89.769, 133.127, 167.05, 205.124, 241.838, 255]],
		[[[0, 20], [128, 128], [255, 235]], [20, 36.881, 53.761, 70.639, 87.515, 104.387, 128, 146.546, 171.826, 213.944, 235]],
		[[[40, 0], [220, 255]], [0, 0, 0, 28.333, 56.667, 85, 124.667, 155.833, 198.333, 255, 255]],
		[[[0, 255], [255, 0]], [255, 235, 215, 195, 175, 155, 127, 105, 75, 25, 0]],
		[[[30, 40], [90, 200], [120, 60], [240, 60]], [40, 40, 79.63, 150, 193.704, 163.704, 60, 60, 60, 60, 60]],
		[straight, at]
	]) {
		const table = curveTable(points);
		at.forEach((x, i) => assert.ok(Math.abs(table[x] - want[i]) < 1e-3, `${JSON.stringify(points)} at ${x}: ${table[x]}, want ${want[i]}`));
	}
});

test('curves are read and written; a straight one is none', () => {
	const bent = [[0, 0], [69, 51], [255, 255]];
	const value = { adjust: { Exposure: 5 }, tools: 2, curves: { all: bent, blue: [[10, 0], [255, 255]] } };
	assert.deepEqual(JSON.parse(writeEdit(readEdit(value))), value);
	assert.equal(writeEdit(readEdit({ adjust: {}, tools: 2, curves: { all: straight, red: [[0, 0], [90, 90], [255, 255]] } })), null);
	assert.deepEqual(JSON.parse(writeEdit(readEdit({ adjust: {}, tools: 2, curves: { red: bent, green: straight } }))), { adjust: {}, tools: 2, curves: { red: bent } });
	// The computer's turn is kept with curves alone, as with a tool.
	assert.equal(JSON.parse(writeEdit({ ...readEdit(null, 1), curves: { all: bent } }, 1)).crop.turns, 3);
	assert.ok(!same(readEdit(null), { ...readEdit(null), curves: { red: bent } }));
});

test('a preset goes from the curves before to its own by its strength', () => {
	const to = { all: [[0, 0], [100, 60], [255, 255]] };
	assert.equal(curvesBetween(undefined, to, 0), undefined);
	assert.equal(curvesBetween(undefined, to, 1), to);
	assert.deepEqual(curvesBetween(undefined, to, 0.5), { all: [[0, 0], [100, 80], [255, 255]] });
	assert.deepEqual(curvesBetween({ red: [[0, 100], [255, 255]] }, undefined, 0.5), { red: [[0, 50], [255, 255]] });
	const many = (from) => ({ all: Array.from({ length: 16 }, (_, i) => [from + 16 * i, 10 * i]) });
	assert.ok(curvesBetween(many(0), many(3), 0.5).all.length === 16);
});
