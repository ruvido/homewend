// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// What the window knows: the settings and the library's overview, read from
// the engine and kept in step with it.
import { forget, pace } from './pace.js';
import { goto } from '$app/navigation';
import { onDestroy } from 'svelte';
import {
	ApiError,
	getCards,
	getChanges,
	getJob,
	getOverview,
	getSettings,
	login,
	putSettings,
	startGet,
	type Card,
	type JobState,
	type Overview,
	type Settings,
	type Developing,
	type Thumbs,
	type Emptying,
	type Backing,
	type ImportNow
} from './api.js';
import type { Sidebar, YearState } from './library.js';
import { chooseUrl } from './places.js';
import { text } from './strings.js';

export const app = $state<{
	settings: Settings;
	overview: Overview | null;
	jobs: Record<string, JobState>;
	/** Seconds left at the speed of the last minute, per account. */
	left: Record<string, number>;
	error: string;
	/** A newer version, offered; and whether it is being installed. */
	update: string;
	updating: boolean;
	/** The takeout picked from the list, per account: a download of it is
	 *  named for it, not for the year 0 it carries. */
	picked: Record<string, string>;
	/** Grows each time the library changed (getChanges), whoever changed it:
	 *  a screen that shows the library reads it again. */
	libraryMoved: number;
	/** Thumbnails being made in the background, when they take a while. */
	thumbs: Thumbs | null;
	/** An Empty Trash under way, for its dialog to show; null when none runs. */
	emptying: Emptying | null;
	/** The phones backing up now, each with how far it has come. */
	backups: Backing[];
	/** The import with a screen to go back to, and whether that screen is open or was left with it: one read and turned down is not shown again. */
	importing: ImportNow | null;
	importScreen: 'open' | 'left' | null;
	/** The page has the Import button itself: the titlebar has none. */
	importHere: boolean;
	/** The people hidden, clicked and not yet saved: the sidebar's ticks. */
	hiding: string[] | null;
	/** The raw files being developed, and the last developed: a photo open is shown again. */
	developing: Developing;
	/** The same, when it takes a while: the sidebar says so. */
	developingLine: Thumbs | null;
	/** The download's strip as closed, by its kind, until it goes (Banner). */
	stripClosed: string;
	/** A thing just done, said for a few seconds (Toast); at tells two alike apart. */
	toast: { text: string; at: number; undo?: () => void } | null;
}>({
	toast: null,
	stripClosed: '',
	settings: {},
	overview: null,
	jobs: {},
	left: {},
	error: '',
	update: '',
	updating: false,
	picked: {},
	libraryMoved: 0,
	thumbs: null,
	emptying: null,
	backups: [],
	importing: null,
	importScreen: null,
	importHere: false,
	hiding: null,
	developing: { done: 0, of: 0, now: [], recent: [] },
	developingLine: null
});

function measure(account: string, j: JobState) {
	const p = j.running ? pace(account, j.done, j.total) : null;
	if (p) app.left[account] = p.left;
	else delete app.left[account];
}

/** How many times each account's download state was written by a start: an
 *  ask sent before a start and answered after it is older, and dropped. */
const writes: Record<string, number> = {};

// The cards in now, one list for the window: looked at every second while a
// screen that shows them is open (the sidebar, the import).
export const cards = $state<{ list: Card[] }>({ list: [] });
export async function lookCards() {
	cards.list = await getCards().catch(() => cards.list);
}
let cardWatchers = 0;
let cardTimer: ReturnType<typeof setInterval> | undefined;
export function watchCards(): () => void {
	if (cardWatchers++ === 0) {
		lookCards();
		cardTimer = setInterval(lookCards, 1000);
	}
	return () => {
		if (--cardWatchers === 0) clearInterval(cardTimer);
	};
}

/** Asks every second where each account's download stands, and whether
 *  the library changed. */
export function watchJobs(): () => void {
	let wasRunning = false;
	let changes: string | undefined;
	let wasMaking = false;
	let wasDeveloping = false;
	// While photos arrive without pause the counts rest REST times as long as
	// they took: read at each photo, the next one would wait for them.
	const REST = 4;
	let restUntil = 0;
	let owed = false;
	const tick = async () => {
		const accounts = app.overview?.accounts ?? [];
		// An account signed out has no download left to ask about or show.
		for (const id of Object.keys(app.jobs)) {
			if (accounts.some((a) => a.id === id)) continue;
			delete app.jobs[id];
			delete app.left[id];
			forget(id);
		}
		for (const a of accounts) {
			const w = writes[a.id];
			try {
				const j = await getJob(a.id);
				if (writes[a.id] !== w) continue;
				app.jobs[a.id] = j;
				measure(a.id, j);
			} catch {
				// The engine went away: the window says so elsewhere.
			}
		}
		// Photos arrive from a download, a card, a phone: the counts follow
		// the catalog, whoever wrote it. A job's end changes its takeouts too.
		const running = Object.values(app.jobs).some((j) => j.running);
		const got = await getChanges().catch(() => null);
		const now = got ? got.changes : changes;
		// Said from the second time on: a few thumbnails are done by then.
		const making = !!got && got.thumbs.done < got.thumbs.of;
		app.thumbs = making && wasMaking ? got.thumbs : null;
		wasMaking = making;
		app.emptying = got && got.emptying.of > 0 ? got.emptying : null;
		app.backups = got?.backups ?? [];
		if (got) app.importing = got.importing;
		if (got) app.developing = got.developing;
		const developing = !!got && got.developing.done < got.developing.of;
		app.developingLine = developing && wasDeveloping ? got.developing : null;
		wasDeveloping = developing;
		const moved = changes !== undefined && now !== changes;
		changes = now;
		if (moved) app.libraryMoved++;
		owed ||= running || wasRunning || moved;
		const began = performance.now();
		if (owed && began >= restUntil) {
			await lookOverview();
			owed = false;
			restUntil = performance.now() + REST * (performance.now() - began);
		}
		// A computer asleep downloads nothing: awake while photos come home.
		if (running !== wasRunning) window.shell?.keepAwake(running);
		wasRunning = running;
	};
	// Asked again a second after the answer, never over one still on its way.
	let t: ReturnType<typeof setTimeout>;
	let gone = false;
	const loop = async () => {
		await tick().catch(() => {});
		if (!gone) t = setTimeout(loop, 1000);
	};
	loop();
	return () => ((gone = true), clearTimeout(t));
}

/** Starts an account's download and keeps the state it starts in: the page
 *  that shows it must not wait a second for the next ask, or it sees no
 *  download and sends the person back to Choose. */
export async function startJob(o: Parameters<typeof startGet>[0]) {
	// Counted as it is sent and as it is answered: an ask in flight across
	// either is older than this.
	writes[o.account] = (writes[o.account] ?? 0) + 1;
	const j = await startGet(o);
	writes[o.account]++;
	app.jobs[o.account] = j;
}

/** What a person is told when a download does not start: what they can do,
 *  never the engine's own words. */
export function startFailure(e: unknown): string {
	switch (e instanceof ApiError && e.status) {
		case 404:
			return text.libraryFirst;
		case 409:
			return text.alreadyBringing;
		case 410:
			return text.libraryGone;
		case 424:
			return text.noBrowser;
	}
	return text.startFailed;
}

/** Carries on with a download that stopped: the same takeout, not a new one
 *  of the same year, which would ask Google again. */
export const resumeJob = (account: string, j: JobState) =>
	startJob({ account, year: j.year, export: j.export || undefined });

/** Every account's download has been asked about at least once. */
export const jobsKnown = () =>
	app.overview !== null && app.overview.accounts.every((a) => a.id in app.jobs);

/** The account whose download the window shows: the one running, or the first. */
export function shownJob(): { account: string; job: JobState } | null {
	const entries = Object.entries(app.jobs);
	const running = entries.find(([, j]) => j.running);
	const any = running ?? entries.find(([, j]) => j.stage || j.error || j.finished);
	return any ? { account: any[0], job: any[1] } : null;
}

export async function refresh() {
	try {
		const [settings] = await Promise.all([getSettings(), lookOverview()]);
		app.settings = settings;
		app.error = '';
	} catch (e) {
		app.error = String(e);
	}
}

// The counts asked last, and the oldest asking still good: on a busy library
// an answer takes seconds, and one asked before the last shown, or before a
// person was shown or hidden, comes late to put the old counts back.
let asked = 0;
let good = 0;
async function lookOverview() {
	const n = ++asked;
	const o = await getOverview();
	if (n < good) return;
	good = n;
	app.overview = o;
}

/** Shows or hides a person's photos, and remembers it. The tick is at once,
 *  for another click to start from; the lists follow once it is saved, as the
 *  engine reads them by what is. */
let saving = Promise.resolve();
let clicks = 0;
export function togglePerson(profile: string): Promise<void> {
	const hidden = new Set(app.hiding ?? app.settings.hidden ?? []);
	if (!hidden.delete(profile)) hidden.add(profile);
	const now = (app.hiding = [...hidden]);
	const click = ++clicks;
	return (saving = saving.then(async () => {
		// Clicked again meanwhile: the last click says it all.
		if (click !== clicks) return;
		try {
			app.settings = await putSettings({ hidden: now });
			good = asked + 1;
			// The next click does not wait for the counts.
			lookOverview().catch(() => {});
		} catch {
			// Not saved: the tick says what is.
		} finally {
			if (click === clicks) app.hiding = null;
		}
	}));
}

/** Every photo not on the disk, of the people shown. */
export const missingTotal = (o: Overview) => Object.values(o.missing).reduce((a, b) => a + b, 0);

/** A person's place in the engine's profiles: their colour, the same everywhere. */
export const personOf = (profile = '') => Math.max(0, app.overview?.profiles.indexOf(profile) ?? 0);
/** An account's person. */
export const personOfAccount = (id: string) => personOf(app.overview?.accounts.find((a) => a.id === id)?.profile);

/** The engine's overview as the sidebar draws it. */
export function sidebarOf(o: Overview): Sidebar {
	return {
		people: o.profiles.map((p, index) => ({ id: p, name: p, email: '', shown: !(app.hiding ?? app.settings.hidden)?.includes(p), index })),
		// An account is its address: Homewend asks Google for nothing more.
		accounts: o.accounts.map((a) => ({ id: a.id, email: a.email, name: a.email, index: o.profiles.indexOf(a.profile) })),
		total: o.total,
		years: o.years.map((y) => ({
			label: y.year || text.noDate,
			count: y.count,
			state: yearState(y.year)
		})),
		albums: o.albums,
		folders: o.folders,
		archived: o.archived,
		trashed: o.trashed,
		favorites: o.favorites,
		videos: o.videos,
		missing: missingTotal(o)
	};
}

/** A year is arriving while a running download still brings photos of it.
 *  Nothing else is said: the library holds photos from anywhere, and one
 *  download's last count says nothing about the year as a whole. */
function yearState(year: string): YearState {
	for (const j of Object.values(app.jobs)) {
		const y = j.years.find((x) => x.year === year);
		if (y && j.running && !(y.of > 0 && y.arrived >= y.of)) return 'arriving';
	}
	return 'none';
}

/** The sign-in open in the system browser, one at a time as the engine
 *  allows, wherever it was started: the account signing in again, or NEW for
 *  a new one; '' when none is. A new account's failure is kept to say. */
export const signIn = $state({ account: '', failed: '', failedAgain: '' });
const NEW = 'new';
/** Any sign-in is open: none can start. */
const busy = () => signIn.account !== '';

/** The new account's sign-in, for a screen that offers it: a failure is said
 *  on that screen only, from when it opens to when it goes, with the line
 *  that stands under the button. Called as the component starts. */
export function signingHere() {
	signIn.failed = '';
	onDestroy(() => (signIn.failed = ''));
	return {
		/** This, a new account's, is open in the browser. */
		get waiting() {
			return signIn.account === NEW;
		},
		get busy() {
			return busy();
		},
		get failed() {
			return signIn.failed;
		},
		get line() {
			return signIn.failed || (signIn.account === NEW ? text.signingIn : text.signInCallSub);
		}
	};
}

export async function signInNew() {
	// Two clicks quicker than the button greys out reach here both.
	if (busy()) return;
	signIn.account = NEW;
	signIn.failed = '';
	const from = location.pathname;
	try {
		const a = await login();
		await refresh();
		// A new account is asked, once, whose photos it holds, wherever the
		// person went meanwhile: nothing else asks it. One already asked
		// goes on to Choose, unless the person went elsewhere.
		if (!app.settings.profiles?.[a.id]) goto(`/profile?account=${encodeURIComponent(a.id)}`);
		else if (location.pathname === from) goto(chooseUrl(a.id));
	} catch (e) {
		// No browser to sign in with is the one failure a person can mend.
		signIn.failed = e instanceof ApiError && e.status === 424 ? text.noBrowser : text.signInFailed;
	} finally {
		signIn.account = '';
	}
}

/** What a place offering an account's sign-in again shows: this account's
 *  browser open (here), or any (busy), when none can start. */
export function signingInAgain(account: () => string) {
	return {
		get here() {
			return signIn.account !== '' && signIn.account === account();
		},
		get busy() {
			return busy();
		},
		/** This account's last sign-in again did not finish. */
		get failed() {
			return signIn.failedAgain !== '' && signIn.failedAgain === account();
		}
	};
}

/** An account signing in again, from whichever place offered it. */
export async function signInAgain(account: string) {
	// Two clicks quicker than the button greys out reach here both.
	if (busy()) return;
	signIn.account = account;
	signIn.failedAgain = '';
	try {
		await login(account);
		await refresh();
		// The download Google's sign-out stopped carries on, as the banner
		// that offered the sign-in promised.
		const j = app.jobs[account];
		if (j?.problem === 'signed-out') await resumeJob(account, j);
	} catch {
		// Not signed in after all: the strip that offered it says that it did
		// not finish, and offers it again. Unsaid, the click looks ignored.
		signIn.failedAgain = account;
	} finally {
		signIn.account = '';
	}
}

// say puts up a Toast, gone by itself after a few seconds; with undo, its Undo.
let toastTimer: ReturnType<typeof setTimeout> | undefined;
export function say(line: string, undo?: () => void) {
	clearTimeout(toastTimer);
	app.toast = { text: line, at: Date.now(), undo };
	toastTimer = setTimeout(() => (app.toast = null), 4000);
}
