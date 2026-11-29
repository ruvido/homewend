// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runnerImport } from 'vite';

const { module } = await runnerImport('/src/lib/format.ts', { configFile: false });

test('a span says the year only of a day not in this one', () => {
	const now = new Date(2026, 10, 24);
	const span = (from, to) => module.span(from, to, now);
	assert.equal(span(new Date(2024, 2, 9), new Date(2026, 9, 2)), 'Mar 2024 → 2 Oct');
	assert.equal(span(new Date(2026, 0, 1), new Date(2026, 9, 2)), '1 Jan → 2 Oct');
	assert.equal(span(new Date(2023, 0, 5), new Date(2025, 11, 31)), 'Jan 2023 → Dec 2025');
});

test('how long ago says now, minutes, hours, yesterday, days, a week, then the day', () => {
	const now = new Date(2026, 10, 29, 15, 0);
	const ago = (d) => module.ago(d, now);
	assert.equal(ago(new Date(2026, 10, 29, 14, 59, 30)), 'now');
	assert.equal(ago(new Date(2026, 10, 29, 14, 45)), '15 min ago');
	assert.equal(ago(new Date(2026, 10, 29, 9, 0)), '6 h ago');
	assert.equal(ago(new Date(2026, 10, 28, 15, 0)), 'yesterday');
	assert.equal(ago(new Date(2026, 10, 26, 10, 0)), '3 days ago');
	assert.equal(ago(new Date(2026, 10, 22, 10, 0)), '1 week ago');
	assert.equal(ago(new Date(2026, 10, 2, 10, 0)), '2 Nov');
	assert.equal(ago(new Date(2025, 4, 2, 10, 0)), '2 May 2025');
	// Late last night is hours ago, not yesterday.
	assert.equal(module.ago(new Date(2026, 10, 28, 23, 0), new Date(2026, 10, 29, 1, 0)), '2 h ago');
});

test('a time ahead of the clock is now; six days are days, seven a week', () => {
	const now = new Date(2026, 10, 29, 15, 0);
	assert.equal(module.ago(new Date(2026, 10, 29, 15, 20), now), 'now');
	assert.equal(module.ago(new Date(2026, 10, 23, 15, 0), now), '6 days ago');
	assert.equal(module.ago(new Date(2026, 10, 22, 15, 0), now), '1 week ago');
});

test('a version kept says today, yesterday or its day, and the time', () => {
	const now = new Date(2026, 10, 29, 15, 0);
	const kept = (d, s = false) => module.kept(d, s, now);
	assert.equal(kept(new Date(2026, 10, 29, 9, 5)), 'Today, 09:05');
	assert.equal(kept(new Date(2026, 10, 28, 21, 2)), 'Yesterday, 21:02');
	assert.equal(kept(new Date(2026, 10, 3, 9, 12)), '3 Nov, 09:12');
	assert.equal(kept(new Date(2025, 10, 3, 9, 12)), '3 Nov 2025, 09:12');
	assert.equal(kept(new Date(2026, 10, 29, 9, 5, 7), true), 'Today, 09:05:07');
});
