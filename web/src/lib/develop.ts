// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// A photo's edit as the editor holds it, and drawn live with WebGL: the
// formulas of docs/edit.md, the same as internal/edit, which draws what is
// kept. This is only the editor's fast picture; the two are compared by a
// probe, within the tolerance edit.md gives.

/** The tools, in the phone's order and by their names in an edit. */
export const tools = ['Exposure', 'Contrast', 'Highlights', 'Shadows', 'Whites', 'Blacks', 'Warmth', 'Tint', 'Vibrance', 'BlackWhite', 'Clarity', 'Sharpen', 'Vignette'] as const;
export type Tool = (typeof tools)[number];
/** The least a tool goes to: those that only add start at 0. */
export const lowest = (t: Tool) => (t === 'BlackWhite' || t === 'Sharpen' ? 0 : -100);
/** What the editor holds the frame to; never changes the picture. */
export const shapes = ['Free', 'Original', 'Square', 'FourFive', 'ThreeTwo', 'SixteenNine'] as const;
export type Shape = (typeof shapes)[number];
const longSide: Partial<Record<Shape, number>> = { Square: 1, FourFive: 5 / 4, ThreeTwo: 3 / 2, SixteenNine: 16 / 9 };

/** docs/edit.md, "The JSON": turns clockwise, flip before them, angle in half degrees, the frame in shares of the turned photo. */
export interface Crop {
	turns: number;
	flip: boolean;
	angle: number;
	x: number;
	y: number;
	w: number;
	h: number;
	shape: Shape;
}
/** The curves, in the order they are drawn: that of the three channels, then each channel's (edit.md, "Curves"). */
export const channels = ['all', 'red', 'green', 'blue'] as const;
export type Channel = (typeof channels)[number];
/** A curve's points: light in and out, 0 to 255, ever farther to the right. */
export type Points = [number, number][];
export type Curves = Partial<Record<Channel, Points>>;
/** The curve that changes nothing. */
export const straight: Points = [[0, 0], [255, 255]];
const isStraight = (p: Points) => p[0][0] === 0 && p[p.length - 1][0] === 255 && p.every(([x, y]) => x === y);
/** The most points a curve has. */
export const mostPoints = 16;

export interface Edit {
	adjust: Partial<Record<Tool, number>>;
	crop: Crop;
	/** Straight ones, a point being placed on them, are not written. */
	curves?: Curves;
	/** The shares of R, G and B in BlackWhite's light, when not W's (edit.md, "mix"). */
	mix?: [number, number, number];
}
const whole: Crop = { turns: 0, flip: false, angle: 0, x: 0, y: 0, w: 1, h: 1, shape: 'Free' };
/** The least a frame's side is, in shares: writers keep it (edit.md). */
const least = 0.05;

/** A crop that leaves the photo as it came: it is dropped (edit.md, "Reading"). */
const none = (c: Crop) => c.turns === 0 && !c.flip && c.angle === 0 && c.w > 0.999 && c.h > 0.999;

/** The curves that change something, none when no one does. */
export function bent(curves: Curves | undefined): Curves | undefined {
	const kept = channels.filter((c) => curves?.[c] && !isStraight(curves[c]));
	return kept.length ? Object.fromEntries(kept.map((c) => [c, curves![c]])) : undefined;
}

/** The edit of a photo from its JSON, null for none; a photo with none and a
 *  computer's turn (anticlockwise) starts turned as it is shown. */
export function readEdit(value: unknown, turn = 0): Edit {
	const v = (value ?? {}) as { adjust?: Record<string, number>; crop?: Partial<Crop>; mix?: unknown; curves?: Curves };
	// As edit.md reads them: whole numbers, cut towards 0, a value past a range its end.
	const int = (x: unknown, lo: number, hi: number) => Math.max(lo, Math.min(hi, Math.trunc(Number(x)) || 0));
	const adjust: Edit['adjust'] = {};
	for (const t of tools) {
		const n = int(v.adjust?.[t], lowest(t), 100);
		if (n) adjust[t] = n;
	}
	const crop = v.crop
		? { ...whole, ...v.crop, turns: ((int(v.crop.turns, -1e9, 1e9) % 4) + 4) % 4, angle: int(v.crop.angle, -90, 90) }
		: { ...whole, turns: value ? 0 : (4 - (turn % 4)) % 4 };
	if (!shapes.includes(crop.shape)) crop.shape = 'Free';
	const m = v.mix;
	// As the engine reads it: only with BlackWhite, and three zeros are W's light.
	const mix = adjust.BlackWhite && Array.isArray(m) && m.length === 3 && m.every((n) => typeof n === 'number') && m.some((n) => n) ? (m.map((n) => Math.max(-2, Math.min(2, n))) as Edit['mix']) : undefined;
	// The engine refused any not as edit.md says.
	const curves = bent(v.curves);
	return { adjust, crop, ...(mix && { mix }), ...(curves && { curves }) };
}

/** The edit's JSON, or null when it is the photo as it came, or only turned
 *  as the computer turned it. A photo the computer turned and shown as its
 *  file has it keeps a crop that changes nothing: it says which way up the
 *  photo is (edit.md, "The computer's turn"). */
export function writeEdit(e: Edit, turn = 0): string | null {
	const adjust = Object.fromEntries(tools.filter((t) => e.adjust[t]).map((t) => [t, Math.round(e.adjust[t]!)]));
	const out: { adjust: object; tools: 2; crop?: Crop; mix?: number[]; curves?: Curves } = { adjust, tools: 2 };
	const curves = bent(e.curves);
	// Only the computer's turn, and nothing else: no edit, and that turn drawn.
	const turnOnly = none({ ...e.crop, turns: (e.crop.turns + turn) % 4 });
	if (!(turnOnly && !Object.keys(adjust).length && !curves) && (!none(e.crop) || turn % 4 !== 0)) {
		// In 32 bits, as the phone keeps them.
		const c = e.crop;
		out.crop = { turns: c.turns, flip: c.flip, angle: c.angle, x: Math.fround(c.x), y: Math.fround(c.y), w: Math.fround(c.w), h: Math.fround(c.h), shape: c.shape };
	}
	// Only with BlackWhite, which alone it changes.
	if (e.mix && adjust.BlackWhite) out.mix = e.mix.map(Math.fround);
	if (curves) out.curves = curves;
	return Object.keys(adjust).length || out.crop || curves ? JSON.stringify(out) : null;
}

/** Two edits that draw the same picture. */
export const same = (a: Edit, b: Edit) => writeEdit(a) === writeEdit(b);

/** A crop of a photo W × H: the frame's size, whole px (w, h) and exact (fw, fh); m the
 *  photo's turn, flip and tilt; centre the frame's middle in the photo turned about its
 *  own middle (S). A point X of the photo is at S = m·(X − middle). */
export function frameOf(crop: Crop, W: number, H: number) {
	if (none(crop)) return { w: W, h: H, fw: W, fh: H, m: [1, 0, 0, 1], centre: [0, 0], ow: W, oh: H };
	const [ow, oh] = crop.turns % 2 ? [H, W] : [W, H];
	// In 32 bits as on the phone: 5 × 0.7 is 4 px, not 3.
	const fw = Math.fround(Math.fround(ow) * Math.fround(crop.w)), fh = Math.fround(Math.fround(oh) * Math.fround(crop.h));
	let vx = crop.x * ow, vy = crop.y * oh;
	for (let i = 0; i < crop.turns; i++) [vx, vy] = [vy, -vx];
	const flip = crop.flip ? -1 : 1;
	vx *= flip;
	const th = (Math.PI / 360) * (180 * crop.turns + crop.angle);
	const sin = Math.sin(th), cos = Math.cos(th);
	const m = [cos * flip, -sin, sin * flip, cos];
	return { w: Math.max(Math.floor(fw + 0.5), 1), h: Math.max(Math.floor(fh + 0.5), 1), fw, fh, m, centre: [m[0] * vx + m[1] * vy, m[2] * vx + m[3] * vy], ow, oh };
}
type Frame = ReturnType<typeof frameOf>;

/** The crop whose frame is centre, fw × fh in S, the rest as c. */
function framed(c: Crop, f: Frame, centre: number[], fw: number, fh: number): Crop {
	const [m0, m1, m3, m4] = f.m;
	// Back through the tilt, the turns and the flip: m is a turn and a mirror, its inverse its transpose.
	let vx = m0 * centre[0] + m3 * centre[1], vy = m1 * centre[0] + m4 * centre[1];
	if (c.flip) vx = -vx;
	for (let i = 0; i < c.turns; i++) [vx, vy] = [-vy, vx];
	return { ...c, x: vx / f.ow, y: vy / f.oh, w: fw / f.ow, h: fh / f.oh };
}

/** Whether the frame's corners are all on the photo, as writers keep them. */
export function fits(c: Crop, W: number, H: number) {
	const f = frameOf(c, W, H);
	if (c.w > 1.0001 || c.h > 1.0001 || c.w < least - 1e-6 || c.h < least - 1e-6) return false;
	const [m0, m1, m3, m4] = f.m;
	const e = 1e-4 * Math.max(W, H);
	for (const [dx, dy] of [[-1, -1], [1, -1], [-1, 1], [1, 1]]) {
		const sx = f.centre[0] + (dx * f.fw) / 2, sy = f.centre[1] + (dy * f.fh) / 2;
		const x = m0 * sx + m3 * sy + W / 2, y = m1 * sx + m4 * sy + H / 2;
		if (x < -e || y < -e || x > W + e || y > H + e) return false;
	}
	return true;
}

/** The crop c, its frame made smaller about its middle until it is on the photo. */
export function fitted(c: Crop, W: number, H: number): Crop {
	if (fits(c, W, H)) return c;
	// The middle itself kept on the photo: from there a small enough frame fits.
	c = { ...c, x: Math.max(-0.5, Math.min(0.5, c.x)), y: Math.max(-0.5, Math.min(0.5, c.y)) };
	let lo = 0, hi = 1;
	for (let i = 0; i < 20; i++) {
		const s = (lo + hi) / 2;
		if (fits({ ...c, w: c.w * s, h: c.h * s }, W, H)) lo = s;
		else hi = s;
	}
	const small = { ...c, w: Math.max(c.w * lo, least), h: Math.max(c.h * lo, least) };
	return fits(small, W, H) ? small : { ...c, x: 0, y: 0, w: Math.max(c.w * lo, least), h: Math.max(c.h * lo, least) };
}

/** The farthest of the way from a crop to another that keeps the frame on the photo. */
function towards(from: Crop, to: Crop, W: number, H: number): Crop {
	if (fits(to, W, H)) return to;
	const at = (s: number): Crop => ({ ...to, x: from.x + (to.x - from.x) * s, y: from.y + (to.y - from.y) * s, w: from.w + (to.w - from.w) * s, h: from.h + (to.h - from.h) * s });
	let lo = 0, hi = 1;
	for (let i = 0; i < 16; i++) {
		const s = (lo + hi) / 2;
		if (fits(at(s), W, H)) lo = s;
		else hi = s;
	}
	return at(lo);
}

/** A quarter turn to the left, the frame turned with the photo. */
export const turnedLeft = (c: Crop): Crop => ({ ...c, turns: (c.turns + 3) % 4, x: c.y, y: -c.x, w: c.h, h: c.w });
/** Seen in a mirror, as it stands. */
export const flipped = (c: Crop): Crop => ({ ...c, flip: !c.flip, turns: (4 - c.turns) % 4, angle: -c.angle, x: -c.x });

/** The frame held to a shape, around what it shows; the same shape again lies down or stands up. */
export function shaped(c: Crop, to: Shape, W: number, H: number): Crop {
	if (to === 'Free') return { ...c, shape: to };
	if (to === 'Original') return fitted({ ...c, x: 0, y: 0, w: 1, h: 1, shape: to }, W, H);
	const f = frameOf(c, W, H);
	const wide = to === c.shape ? f.fw < f.fh : f.ow >= f.oh;
	const ratio = wide ? longSide[to]! : 1 / longSide[to]!;
	const fw = Math.max(f.fw, f.fh * ratio);
	let w = fw / f.ow, h = fw / ratio / f.oh;
	// Wider or taller than the photo: as large as it holds, the shape kept.
	const over = Math.max(w, h, 1);
	w /= over;
	h /= over;
	return fitted({ ...c, w, h, shape: to }, W, H);
}

/** The ratio a shape holds the frame to, width over height, for a crop; none for Free. */
function ratioOf(c: Crop, W: number, H: number): number | undefined {
	if (c.shape === 'Free') return undefined;
	const f = frameOf(c, W, H);
	return f.fw / f.fh;
}

/** The frame moved and its sides moved by d (in S), sides: which sides move
 *  (-1 left or top, 1 right or bottom, 0 none, both 0: the whole frame);
 *  a shape is kept. Never off the photo. */
export function dragged(c: Crop, W: number, H: number, hx: number, hy: number, d: [number, number]): Crop {
	const f = frameOf(c, W, H);
	let [cx, cy] = f.centre;
	let { fw, fh } = f;
	if (!hx && !hy) {
		cx += d[0];
		cy += d[1];
	} else {
		let dw = hx * d[0], dh = hy * d[1];
		const ratio = ratioOf(c, W, H);
		if (ratio) {
			// One side for both: the one moved farther.
			const grow = Math.abs(hx ? dw / fw : 0) >= Math.abs(hy ? dh / fh : 0) && hx ? dw / fw : dh / fh;
			dw = fw * grow;
			dh = fh * grow;
		}
		const minW = least * f.ow, minH = least * f.oh;
		const nw = Math.max(fw + dw, minW), nh = Math.max(fh + dh, minH);
		// The side across from the one moved stays where it is.
		cx += (hx * (nw - fw)) / 2;
		cy += (hy * (nh - fh)) / 2;
		fw = nw;
		fh = nh;
	}
	return towards(c, framed(c, f, [cx, cy], fw, fh), W, H);
}

/** The curve through points, its light out (0 to 255) at each light in: its
 *  definition, the engine's points.table (edit.md, "Curves"). */
export function curveTable(points: Points): Float32Array {
	const last = points.length - 1;
	const x = points.map((p) => p[0]), y = points.map((p) => p[1]);
	const rise = Array.from({ length: last }, (_, i) => (y[i + 1] - y[i]) / (x[i + 1] - x[i]));
	const slope = x.map((_, i) => {
		if (!i || i === last) return rise[0];
		const a = x[i] - x[i - 1], b = x[i + 1] - x[i];
		const mean = (rise[i - 1] * b + rise[i] * a) / (a + b);
		return (Math.sign(rise[i - 1]) + Math.sign(rise[i])) * Math.min(Math.abs(rise[i - 1]), Math.abs(rise[i]), Math.abs(mean) / 2);
	});
	if (last > 1) {
		slope[0] = (3 * rise[0] - slope[1]) / 2;
		slope[last] = (3 * rise[last - 1] - slope[last - 1]) / 2;
	}
	let k = 0;
	return Float32Array.from({ length: 256 }, (_, i) => {
		const at = Math.min(Math.max(i, x[0]), x[last]);
		while (k < last - 1 && at > x[k + 1]) k++;
		const h = x[k + 1] - x[k], u = (at - x[k]) / h, v = 1 - u;
		return v * v * (1 + 2 * u) * y[k] + u * u * (3 - 2 * u) * y[k + 1] + h * u * v * (v * slope[k] - u * slope[k + 1]);
	});
}

/** The curves on their way from one set to another, share 0 to 1: a preset at less than its full strength. */
export function curvesBetween(from: Curves | undefined, to: Curves | undefined, share: number): Curves | undefined {
	if (share === 0 || share === 1) return share ? to : from;
	const out: Curves = {};
	for (const c of channels) {
		const a = from?.[c] ?? straight, b = to?.[c] ?? straight;
		const all = [...new Set([...a, ...b].map((p) => p[0]))].sort((m, n) => m - n);
		// shortcut: two curves of more points together than one may have keep those of the one gone to.
		const xs = all.length > mostPoints ? b.map((p) => p[0]) : all;
		const [ta, tb] = [curveTable(a), curveTable(b)];
		out[c] = xs.map((x) => [x, Math.round(ta[x] + (tb[x] - ta[x]) * share)]);
	}
	return bent(out);
}

// The shader: docs/edit.md, "The order", a to h, each px of what is drawn.
/** The weights of light in R, G, B: the shader's W. */
const light: [number, number, number] = [0.2126, 0.7152, 0.0722];
const fragment = `#version 300 es
precision highp float;
uniform sampler2D photo, base, curves;
uniform vec2 size, frameSize;
uniform mat3 toPhoto, toFrame;
uniform float v[13];
uniform vec3 gain, mix;
uniform float stops, white, height, steep, sharpen;
uniform bool cropping, greyFirst, curved;
out vec4 color;
const vec3 W = vec3(${light.join(', ')});
float lin(float c) { return c <= 0.04045 ? c / 12.92 : pow((c + 0.055) / 1.055, 2.4); }
float enc(float l) { return l <= 0.0031308 ? 12.92 * l : 1.055 * pow(l, 1.0 / 2.4) - 0.055; }
// f's grey: the light of k by mix.
float grey(vec3 k) { return enc(clamp(dot(mix, vec3(lin(k.r), lin(k.g), lin(k.b))), 0.0, 1.0)); }
// The px the tools work on: with a mix, f first, rounded to bytes (edit.md, "The order", 2).
vec3 first(vec3 c) {
	if (!greyFirst) return c;
	float g = grey(c);
	return floor((g + (c - g) * (1.0 - v[9])) * 255.0 + 0.5) / 255.0;
}
float end(float x, float up, float still) {
	if (up == 0.0) return x;
	float n = -0.2 * up;
	float t = max((x - n) / (1.0 - n), 0.0), s = max((still - n) / (1.0 - n), 0.0);
	return t / (t + s * (1.0 - still) / (still * (1.0 - s)) * (1.0 - t));
}
float curve(float e) {
	// The shoulder: lin, a pow, only where Exposure is up.
	if (stops > 1.0) {
		float l = lin(e);
		if (l > 0.5) {
			float p = (stops - 0.5) / 0.5, u = (l - 0.5) / 0.5;
			e = enc(0.5 + 0.5 * u * (1.0 + u / (p * p)) / (1.0 + u));
		}
	}
	e = clamp(e, 0.0, 1.0);
	if (v[1] != 0.0) {
		float f = steep * (0.46 - e);
		e = clamp(e < 0.46 ? 0.46 * e / (e + f) : 1.0 + 0.54 * (e - 1.0) / (1.0 - e - f), 0.0, 1.0);
	}
	return end(1.0 - end(1.0 - e, -v[4], 0.54), v[5], 0.46);
}
// The curve in a row of curves, all's the first, at e: straight between its 256 values.
float bend(int row, float e) {
	float t = 255.0 * clamp(e, 0.0, 1.0);
	int i = min(int(t), 254);
	float a = texelFetch(curves, ivec2(i, row), 0).r, b = texelFetch(curves, ivec2(i + 1, row), 0).r;
	return (a + (b - a) * (t - float(i))) / 255.0;
}
float lift(float m) {
	m = max(m, 4.0 / 2049.0);
	if (m >= white) return 1.0;
	float a = v[3] > 0.0 ? 1.8 : 0.8, b = v[2] < 0.0 ? 1.8 : 0.8;
	float k = min(white, 1.0), s = m / k, u = max(1.0 - s / 0.6, 0.0);
	s *= 1.0 + v[3] * a * u * u;
	float h = min(k * s / white, 1.0);
	u = max(1.0 - (1.0 - h) / 0.6, 0.0);
	h = 1.0 - (1.0 - h) * (1.0 - v[2] * b * u * u);
	return white * h / m;
}
void main() {
	vec3 px = vec3(gl_FragCoord.x, height - gl_FragCoord.y, 1.0);
	vec2 X = (toPhoto * px).xy;
	if (cropping && (X.x < 0.0 || X.y < 0.0 || X.x > size.x || X.y > size.y)) {
		color = vec4(0.0);
		return;
	}
	vec2 uv = X / size;
	vec4 src = texture(photo, uv);
	vec3 c = first(src.rgb), e;
	for (int i = 0; i < 3; i++) e[i] = enc(lin(c[i]) * gain[i]);
	if (v[2] != 0.0 || v[3] != 0.0) e *= lift(max(max(e.r, e.g), e.b));
	e = vec3(curve(e.r), curve(e.g), curve(e.b));
	if (curved) for (int i = 0; i < 3; i++) e[i] = bend(i + 1, bend(0, e[i]));
	if (v[10] != 0.0) {
		vec2 b = texture(base, uv).rg;
		float d = dot(W, c) - (greyFirst ? b.r + (b.g - b.r) * v[9] : b.r), m = dot(W, e);
		e += v[10] * d / (1.0 + 4.0 * abs(d)) * 4.0 * m * (1.0 - m);
	}
	if (v[8] != 0.0) {
		float top = max(max(e.r, e.g), e.b), low = min(min(e.r, e.g), e.b);
		float hue = top == e.r && low == e.b && top > low ? (e.g - e.b) / (top - low) : 0.0;
		float s = 1.0 + v[8] * clamp(1.0 - (top - low), 0.0, 1.0) * (1.0 - 2.4 * hue * (1.0 - hue));
		float g = dot(W, e);
		e = g + (e - g) * s;
	}
	if (v[9] != 0.0 && !greyFirst) {
		float g = grey(clamp(e, 0.0, 1.0));
		e = g + (e - g) * (1.0 - v[9]);
	}
	if (sharpen != 0.0) {
		// The four neighbours one canvas px away, as on the phone's preview: at
		// any scale the edge is seen. Past the photo's edge, the px's own light.
		float here = dot(W, c), around = 0.0;
		vec2 across = toPhoto[0].xy / size, down = toPhoto[1].xy / size;
		for (int k = 0; k < 4; k++) {
			vec2 at = uv + (k < 2 ? across : down) * (k % 2 == 0 ? -1.0 : 1.0);
			around += all(greaterThanEqual(at, vec2(0.0))) && all(lessThanEqual(at, vec2(1.0))) ? dot(W, first(texture(photo, at).rgb)) : here;
		}
		e += sharpen * (here - around / 4.0);
	}
	if (v[12] != 0.0) {
		vec2 at = floor((toFrame * px).xy) - frameSize / 2.0;
		float t = clamp((length(at) / (length(frameSize) / 2.0) - 0.4) / 0.6, 0.0, 1.0);
		e *= 1.0 - 0.6 * v[12] * t * t * (3.0 - 2.0 * t);
	}
	color = vec4(clamp(e, 0.0, 1.0), src.a);
}`;
const vertex = `#version 300 es
in vec2 at;
void main() { gl_Position = vec4(at, 0.0, 1.0); }`;

/** Daylight's linear sRGB at m mired (edit.md, a). */
function daylight(m: number) {
	const t = m / 1000;
	const x = m >= 1000 / 7 ? ((-4.607 * t + 2.9678) * t + 0.09911) * t + 0.244063 : ((-2.0064 * t + 1.9018) * t + 0.24748) * t + 0.23704;
	const y = -3 * x * x + 2.87 * x - 0.275;
	const X = x / y, Z = (1 - x - y) / y;
	return [3.2404542 * X - 1.5371385 - 0.4985314 * Z, -0.969266 * X + 1.8760108 + 0.041556 * Z, 0.0556434 * X - 0.2040259 + 1.0572252 * Z];
}
/** Exposure, Warmth and Tint: what each channel's linear light is multiplied by (edit.md, a); v by tool, stops Exposure's. */
export function gain(v: number[], stops: number) {
	const m0 = 1000000 / 6504, from = daylight(m0), to = daylight(m0 + 75 * v[6]);
	const q = to.map((x, i) => (x / from[i]) * (i === 1 ? Math.pow(2, -0.5 * v[7]) : 1));
	const keep = light[0] * q[0] + light[1] * q[1] + light[2] * q[2];
	return q.map((x) => (x / keep) * stops);
}
/** Sharpen's share of a px's difference from its neighbours (edit.md, g); v by tool. */
export const sharpness = (v: number[]) => 1.5 * v[tools.indexOf('Sharpen')];
export const lin = (c: number) => (c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4));
export const enc = (l: number) => (l <= 0.0031308 ? 12.92 * l : 1.055 * Math.pow(l, 1 / 2.4) - 0.055);

/** The size of Clarity's base of a picture w × h: 96 on the long side. */
function baseSize(w: number, h: number) {
	const long = Math.max(w, h);
	return [Math.max(Math.floor((192 * w + long) / (2 * long)), 1), Math.max(Math.floor((192 * h + long) / (2 * long)), 1)];
}

/** lin of each byte; enc by the square root of light, at every 1/4096, as the engine's tables. */
const linear = Float64Array.from({ length: 256 }, (_, c) => lin(c / 255));
const encBySqrt = Float64Array.from({ length: 4097 }, (_, i) => enc((i / 4096) ** 2));

/** Clarity's base: the light of the whole picture, blurred, 96 on the long side (edit.md, d); with a mix, that of it all grey too, as two bytes a px, which the shader blends by BlackWhite. */
export function baseOf(px: Uint8ClampedArray, w: number, h: number, mix: number[] | undefined) {
	const [bw, bh] = baseSize(w, h);
	const colour = lightOf(px, w, h, bw, bh, (r, g, b) => light[0] * r + light[1] * g + light[2] * b);
	const grey = mix ? lightOf(px, w, h, bw, bh, (r, g, b) => Math.round(255 * encBySqrt[Math.round(4096 * Math.sqrt(Math.min(Math.max(mix[0] * linear[r] + mix[1] * linear[g] + mix[2] * linear[b], 0), 1)))])) : colour;
	const bytes = new Uint8Array(2 * bw * bh);
	for (let i = 0; i < bw * bh; i++) [bytes[2 * i], bytes[2 * i + 1]] = [colour[i], grey[i]];
	return { bw, bh, bytes };
}

/** A base of the light of each px read, by of, in bytes. */
function lightOf(px: Uint8ClampedArray, w: number, h: number, bw: number, bh: number, of: (r: number, g: number, b: number) => number) {
	let values = new Float32Array(bw * bh), other = new Float32Array(bw * bh);
	for (let j = 0; j < 8 * bh; j++) {
		const row = Math.floor(((2 * j + 1) * h) / (16 * bh)) * w;
		for (let i = 0; i < 8 * bw; i++) {
			const p = 4 * (row + Math.floor(((2 * i + 1) * w) / (16 * bw)));
			values[Math.floor(j / 8) * bw + Math.floor(i / 8)] += of(px[p], px[p + 1], px[p + 2]) / 64;
		}
	}
	// A box of 5 along lines of n values, step apart.
	const blur = (to: Float32Array, from: Float32Array, lines: number, n: number, step: number) => {
		const across = step === 1 ? n : 1;
		for (let l = 0; l < lines; l++)
			for (let i = 0; i < n; i++) {
				let sum = 0;
				for (let k = i - 2; k <= i + 2; k++) sum += from[l * across + Math.min(Math.max(k, 0), n - 1) * step];
				to[l * across + i * step] = sum / 5;
			}
	};
	for (let r = 0; r < 3; r++) {
		blur(other, values, bh, bw, 1);
		blur(values, other, bw, bh, bw);
	}
	return Uint8Array.from(values, (v) => Math.min(Math.max(Math.trunc(v + 0.5), 0), 255));
}

/** The photo developed with an edit into a canvas, by the GPU. */
export class Developer {
	private gl: WebGL2RenderingContext;
	private program: WebGLProgram;
	private photo: WebGLTexture;
	private base: WebGLTexture;
	private curves: WebGLTexture;
	private where = new Map<string, WebGLUniformLocation | null>();
	private img?: CanvasImageSource;
	/** What Clarity's base was made for: the photo's mix, null for none yet. */
	private baseFor: string | null = null;
	/** The curves in their texture. */
	private curvesOf?: Curves;
	W = 0;
	H = 0;

	constructor(private canvas: HTMLCanvasElement) {
		const gl = canvas.getContext('webgl2', { premultipliedAlpha: false, antialias: false });
		if (!gl) throw new Error('no WebGL 2');
		this.gl = gl;
		const shader = (type: number, source: string) => {
			const s = gl.createShader(type)!;
			gl.shaderSource(s, source);
			gl.compileShader(s);
			if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s) ?? 'shader');
			return s;
		};
		this.program = gl.createProgram()!;
		gl.attachShader(this.program, shader(gl.VERTEX_SHADER, vertex));
		gl.attachShader(this.program, shader(gl.FRAGMENT_SHADER, fragment));
		gl.linkProgram(this.program);
		if (!gl.getProgramParameter(this.program, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(this.program) ?? 'program');
		gl.useProgram(this.program);
		gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
		gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
		const at = gl.getAttribLocation(this.program, 'at');
		gl.enableVertexAttribArray(at);
		gl.vertexAttribPointer(at, 2, gl.FLOAT, false, 0, 0);
		this.photo = gl.createTexture()!;
		this.base = gl.createTexture()!;
		this.curves = gl.createTexture()!;
		gl.uniform1i(this.at('photo'), 0);
		gl.uniform1i(this.at('base'), 1);
		gl.uniform1i(this.at('curves'), 2);
	}

	/** The GPU's memory given back: the browser keeps only a few contexts. */
	release() {
		this.gl.getExtension('WEBGL_lose_context')?.loseContext();
	}

	private at(name: string) {
		if (!this.where.has(name)) this.where.set(name, this.gl.getUniformLocation(this.program, name));
		return this.where.get(name)!;
	}

	/** The photo to develop, upright and in sRGB, as the engine reads it; a
	 *  smaller copy of it is drawn in the size of the photo, W × H. */
	setPhoto(img: ImageBitmap, W = img.width, H = img.height) {
		const gl = this.gl;
		this.W = W;
		this.H = H;
		this.img = img;
		this.baseFor = null;
		gl.activeTexture(gl.TEXTURE0);
		gl.bindTexture(gl.TEXTURE_2D, this.photo);
		// Its own bytes: no colour management, nothing premultiplied.
		gl.pixelStorei(gl.UNPACK_COLORSPACE_CONVERSION_WEBGL, gl.NONE);
		gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false);
		gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, gl.RGBA, gl.UNSIGNED_BYTE, img);
		gl.generateMipmap(gl.TEXTURE_2D);
		// Drawn smaller than it is, mipmaps keep it from shimmering; at its own size they are not read.
		gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
		gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
		for (const p of [gl.TEXTURE_WRAP_S, gl.TEXTURE_WRAP_T]) gl.texParameteri(gl.TEXTURE_2D, p, gl.CLAMP_TO_EDGE);
	}

	// Clarity's base, made the first time Clarity is used on this photo, and again for another mix.
	private ensureBase(mix: number[] | undefined) {
		const key = mix ? `${mix}` : '';
		if (this.baseFor === key || !this.img) return;
		const gl = this.gl;
		// Only the px the base reads: the grid of 8 a base px, each the px under its
		// middle, as a drawing without smoothing takes them.
		const [gw, gh] = baseSize(this.W, this.H).map((n) => 8 * n);
		const c = new OffscreenCanvas(gw, gh).getContext('2d')!;
		c.imageSmoothingEnabled = false;
		c.drawImage(this.img, 0, 0, gw, gh);
		const { bw, bh, bytes } = baseOf(c.getImageData(0, 0, gw, gh).data, gw, gh, mix);
		gl.activeTexture(gl.TEXTURE1);
		gl.bindTexture(gl.TEXTURE_2D, this.base);
		gl.pixelStorei(gl.UNPACK_ALIGNMENT, 1);
		gl.texImage2D(gl.TEXTURE_2D, 0, gl.RG8, bw, bh, 0, gl.RG, gl.UNSIGNED_BYTE, bytes);
		gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
		gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
		for (const p of [gl.TEXTURE_WRAP_S, gl.TEXTURE_WRAP_T]) gl.texParameteri(gl.TEXTURE_2D, p, gl.CLAMP_TO_EDGE);
		gl.activeTexture(gl.TEXTURE0);
		this.baseFor = key;
	}

	/** The curves' tables, one a row, given to the shader when they are others. */
	private setCurves(curves: Curves) {
		if (this.curvesOf === curves) return;
		const gl = this.gl;
		const rows = new Float32Array(channels.length * 256);
		channels.forEach((c, i) => rows.set(curveTable(curves[c] ?? straight), i * 256));
		gl.activeTexture(gl.TEXTURE2);
		gl.bindTexture(gl.TEXTURE_2D, this.curves);
		gl.texImage2D(gl.TEXTURE_2D, 0, gl.R32F, 256, channels.length, 0, gl.RED, gl.FLOAT, rows);
		for (const p of [gl.TEXTURE_MIN_FILTER, gl.TEXTURE_MAG_FILTER]) gl.texParameteri(gl.TEXTURE_2D, p, gl.NEAREST);
		gl.activeTexture(gl.TEXTURE0);
		this.curvesOf = curves;
	}

	/** How many px of the edit's picture are of each value, by curve (all's by their light): what its curves work
	 *  on, the photo as Exposure to Blacks leave it, within the crop; read off this canvas. */
	histograms(e: Edit): Record<Channel, number[]> {
		const adjust = { ...e.adjust };
		for (const t of ['Clarity', 'Vibrance', 'Sharpen', 'Vignette'] as const) delete adjust[t];
		// With a mix BlackWhite is drawn first; without, after the curves.
		if (!e.mix) delete adjust.BlackWhite;
		this.draw({ ...e, adjust, curves: undefined }, false);
		const gl = this.gl, { width, height } = this.canvas;
		const px = new Uint8Array(4 * width * height);
		gl.readPixels(0, 0, width, height, gl.RGBA, gl.UNSIGNED_BYTE, px);
		const out = Object.fromEntries(channels.map((c) => [c, Array<number>(256).fill(0)])) as Record<Channel, number[]>;
		for (let i = 0; i < px.length; i += 4) {
			out.all[Math.round(light[0] * px[i] + light[1] * px[i + 1] + light[2] * px[i + 2])]++;
			out.red[px[i]]++;
			out.green[px[i + 1]]++;
			out.blue[px[i + 2]]++;
		}
		return out;
	}

	/** Where S is on a canvas cw × ch while cropping: S units a canvas px, and the S of its top left. */
	cropView(e: Edit, cw: number, ch: number) {
		const f = frameOf(e.crop, this.W, this.H);
		const [m0, m1, m3, m4] = f.m;
		let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
		for (const [dx, dy] of [[-1, -1], [1, -1], [-1, 1], [1, 1]]) {
			const sx = (m0 * dx * this.W + m1 * dy * this.H) / 2, sy = (m3 * dx * this.W + m4 * dy * this.H) / 2;
			[x0, y0, x1, y1] = [Math.min(x0, sx), Math.min(y0, sy), Math.max(x1, sx), Math.max(y1, sy)];
		}
		const k = Math.max((x1 - x0) / cw, (y1 - y0) / ch);
		return { k, o: [(x0 + x1) / 2 - (cw * k) / 2, (y0 + y1) / 2 - (ch * k) / 2], frame: f };
	}

	/** Draws the edit into the canvas, as large as it is: the frame alone, filling it,
	 *  or, cropping, the whole photo turned about its middle with the frame on it. */
	draw(e: Edit, cropping: boolean) {
		const gl = this.gl;
		const cw = this.canvas.width, ch = this.canvas.height;
		const f = frameOf(e.crop, this.W, this.H);
		const [m0, m1, m3, m4] = f.m;
		// From a canvas px to S: S = o + px·k.
		let kx: number, ky: number, o: number[];
		if (cropping) {
			const v = this.cropView(e, cw, ch);
			kx = ky = v.k;
			o = v.o;
		} else {
			kx = f.fw / cw;
			ky = f.fh / ch;
			o = [f.centre[0] - f.fw / 2, f.centre[1] - f.fh / 2];
		}
		// X = mᵀ·S + middle; the frame's px = S − its middle + its half.
		const cx = this.W / 2, cy = this.H / 2;
		gl.uniformMatrix3fv(this.at('toPhoto'), false, [m0 * kx, m1 * kx, 0, m3 * ky, m4 * ky, 0, m0 * o[0] + m3 * o[1] + cx, m1 * o[0] + m4 * o[1] + cy, 1]);
		gl.uniformMatrix3fv(this.at('toFrame'), false, [kx, 0, 0, 0, ky, 0, o[0] - f.centre[0] + f.fw / 2, o[1] - f.centre[1] + f.fh / 2, 1]);
		gl.uniform2f(this.at('size'), this.W, this.H);
		gl.uniform2f(this.at('frameSize'), f.w, f.h);
		gl.uniform1f(this.at('height'), ch);
		gl.uniform1i(this.at('cropping'), cropping ? 1 : 0);
		const v = tools.map((t) => (e.adjust[t] ?? 0) / 100);
		gl.uniform1fv(this.at('v'), v);
		// a: Exposure, Warmth and Tint, worked once per edit.
		const stops = Math.pow(2, 4 * v[0]);
		gl.uniform3fv(this.at('gain'), gain(v, stops));
		// As the engine reads it: a mix only with BlackWhite.
		const mix = v[9] ? e.mix : undefined;
		gl.uniform3fv(this.at('mix'), mix ?? light);
		gl.uniform1i(this.at('greyFirst'), mix ? 1 : 0);
		gl.uniform1f(this.at('sharpen'), sharpness(v));
		gl.uniform1f(this.at('stops'), stops);
		gl.uniform1f(this.at('steep'), Math.pow(2.5, v[1]));
		gl.uniform1f(this.at('white'), enc(stops));
		// Its mix's, kept while BlackWhite moves, through 0 too.
		if (v[10]) this.ensureBase(e.mix);
		gl.uniform1i(this.at('curved'), e.curves ? 1 : 0);
		if (e.curves) this.setCurves(e.curves);
		gl.viewport(0, 0, cw, ch);
		gl.clearColor(0, 0, 0, 0);
		gl.clear(gl.COLOR_BUFFER_BIT);
		gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
	}
}
