// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

import { text } from './strings.js';

/** Bytes as a person reads them: 91 GB, 812 MB. */
export function bytes(n: number): string {
	const units = ['B', 'KB', 'MB', 'GB', 'TB'];
	let i = 0;
	while (n >= 1000 && i < units.length - 1) {
		n /= 1000;
		i++;
	}
	return `${n < 10 && i > 0 ? n.toFixed(1) : Math.round(n)} ${units[i]}`;
}

/** A duration as a person says it roughly: 9 h, 25 min. */
export function roughly(seconds: number): string {
	return seconds >= 3600 ? `${Math.round(seconds / 3600)} h` : `${Math.max(1, Math.round(seconds / 60))} min`;
}

/** A day as the window writes it everywhere: 3 Nov. */
export function day(d: Date): string {
	return `${d.getDate()} ${text.monthNames[d.getMonth()].slice(0, 3)}`;
}

/** From one day to another, each with its year in place of its day when it
 *  is not this year's: Mar 2024 → 2 Oct. */
export function span(from: Date, to: Date, now = new Date()): string {
	const end = (d: Date) => (d.getFullYear() === now.getFullYear() ? day(d) : `${text.monthNames[d.getMonth()].slice(0, 3)} ${d.getFullYear()}`);
	return `${end(from)} → ${end(to)}`;
}

/** How long ago, as a person says it: now, 15 min ago, 6 h ago, yesterday,
 *  3 days ago, 1 week ago; older, its day, with the year when not this one. */
export function ago(d: Date, now = new Date()): string {
	const min = Math.floor((now.getTime() - d.getTime()) / 60_000);
	if (min < 1) return text.ago.now;
	if (min < 60) return text.ago.min(min);
	const midnight = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
	const days = Math.round((midnight(now) - midnight(d)) / 86_400_000);
	// Late last night is still hours ago, not yesterday.
	if (days === 0 || min < 6 * 60) return text.ago.h(Math.floor(min / 60));
	if (days === 1) return text.ago.yesterday;
	if (days < 7) return text.ago.days(days);
	if (days < 14) return text.ago.week;
	return d.getFullYear() === now.getFullYear() ? day(d) : `${day(d)} ${d.getFullYear()}`;
}

const clockFormat = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' });

/** A time of day as the window writes it: 09:41. */
export function clock(d: Date): string {
	return clockFormat.format(d);
}

// A photo's date is the clock its camera showed, kept as UTC: read in UTC,
// it is that clock, wherever the window runs.
const takenDayFormat = new Intl.DateTimeFormat('en-GB', { timeZone: 'UTC', day: 'numeric', month: 'long', year: 'numeric' });
const takenTimeFormat = new Intl.DateTimeFormat('en-GB', { timeZone: 'UTC', hour: '2-digit', minute: '2-digit' });

/** The day a photo was taken: 14 July 2019. */
export function takenDay(d: Date): string {
	return takenDayFormat.format(d);
}

/** The time a photo was taken: 18:32. */
export function takenTime(d: Date): string {
	return takenTimeFormat.format(d);
}

/** When a photo was taken: 14 July 2019, 18:32. */
export function takenAt(d: Date): string {
	return `${takenDay(d)}, ${takenTime(d)}`;
}
