<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- I1–I8: a card or a folder, what comes in, the copy, a card taken out, the end.
     Each title answers what a person wants to know there; the numbers that
     matter are the biggest thing on the screen. -->
<script lang="ts">
	import Pill from '#lib/components/Pill.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { goto } from '$app/navigation';
	import { onMount, tick as drawn, untrack } from 'svelte';
	import { throttled } from '#lib/settled.js';
	import { page } from '$app/state';
	import AskWhose from '#lib/components/AskWhose.svelte';
	import { Tween } from 'svelte/motion';
	import { curve, ms, swap } from '#lib/motion.js';
	import Skeleton from '#lib/components/Skeleton.svelte';
	import { app, cards as cardList, lookCards, refresh, watchCards } from '#lib/app.svelte.js';
	import {
		ApiError,
		BRING_ALL_BACK,
		getImported,
		getImport,
		getLibrary,
		planImport,
		startImport,
		startTakeout,
		stopImport,
		type GridPhoto,
		againImport,
		type Choice,
		type Filed,
		type GroupDating,
		type ImportAsk,
		type ImportGroup,
		type ImportPlan,
		type Redate,
		type ImportState
	} from '#lib/api.js';
	import { bytes, localNow, roughly, shortPath, takenSpan } from '#lib/format.js';
	import { forget, pace } from '#lib/pace.js';
	import { text } from '#lib/strings.js';
	import { urlOf } from '#lib/places.js';
	import PrimaryButton from '#lib/components/PrimaryButton.svelte';
	import SecondaryButton from '#lib/components/SecondaryButton.svelte';
	import DatePicker from '#lib/components/DatePicker.svelte';
	import Check from '#lib/components/Check.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import ImportDates from './ImportDates.svelte';
	import ImportPick from './ImportPick.svelte';
	import Arrived from '#lib/components/Arrived.svelte';
	import YearsPanel from '#lib/components/YearsPanel.svelte';

	let im = $state<ImportState | null>(null);
	// A look again of the plan on screen keeps it there, untouchable, until
	// the new one comes: a tick does not flash the reading screen.
	let kept = $state<ImportPlan | undefined>();
	const plan = $derived(im?.plan ?? kept);
	const cards = $derived(cardList.list);
	// The library's disk.
	let disk = $state<Partial<Awaited<ReturnType<typeof getLibrary>>> & { free: number }>({ free: 0 });
	// An import that ended before this window opened is not shown again: the
	// screen starts at the choice. One under way, or a card out, is.
	let choosing = $state(true);

	// Whose photos they are: asked each time a card or a folder is brought in
	// (P6), nobody chosen beforehand.
	let profile = $state('');
	// What waits for that answer: a card's path, or a folder or a takeout's
	// zips still to choose.
	let pending = $state<string | null>(null);
	const FOLDER = '';
	// No path starts with a NUL.
	const TAKEOUT = '\0takeout';
	function whose(p: string) {
		const dir = pending;
		pending = null;
		profile = p;
		if (dir === FOLDER) chooseFolder();
		else if (dir === TAKEOUT) chooseZips();
		else if (dir) bringIn(dir);
	}

	// I0: the source chosen in the Import dialog, a card, a folder or a
	// takeout's zips, goes on to whose photos they are; the address is then
	// left plain.
	$effect(() => {
		const q = page.url.searchParams;
		if (!ready || (!q.has('card') && !q.has('folder') && !q.has('takeout'))) return;
		goto('/import', { replaceState: true });
		// A run under way, or waiting for its card, is what the screen shows.
		if (held) return;
		choosing = true;
		pending = q.has('takeout') ? TAKEOUT : (q.get('card') ?? FOLDER);
	});

	// Where what the run placed is seen: its own import (IM2), the library
	// before it has one.
	const seen = $derived(im?.record ? urlOf({ kind: 'import', id: im.record }) : '/library');
	// How the folder is named on every screen, as the engine names it.
	const name = $derived(im?.top ?? '');
	// Said by the engine when the run began: a card taken out is no longer
	// in the list, and is still a card.
	const isCard = $derived(!!im?.card);
	// A run under way, or waiting for its card: the screen is its, and no other starts.
	const held = $derived(!!im?.running || im?.problem === 'taken-out');

	type View = 'choose' | 'reading' | 'plan' | 'copying' | 'taken-out' | 'done' | 'stopped' | 'failed';
	const view = $derived<View>(
		!im || (choosing && !held)
			? 'choose'
			: im.running
				? im.kind === 'plan'
					? kept
						? 'plan'
						: 'reading'
					: 'copying'
				: im.problem === 'taken-out'
					? 'taken-out'
					: im.kind !== 'plan' && im.imported && !im.error
						? im.stopped
							? 'stopped'
							: 'done'
						: im.kind === 'plan' && im.plan && !im.error
							? 'plan'
							: im.stopped
								? 'choose'
								: 'failed'
	);

	async function load() {
		try {
			const s = await getImport();
			// The cards are looked at again before a card taken out is shown:
			// a list from before it came out would carry the copy on at once.
			if (s.problem === 'taken-out') await lookCards();
			im = s;
		} catch {
			// The engine answers within a second; the next ask will do.
		}
	}
	// Stop: the engine answers where it stands, the look back at the start;
	// unanswered, the next ask shows it.
	async function stop(choose = false) {
		try {
			im = await stopImport();
			if (choose) choosing = true;
		} catch {
			// The engine answers within a second; the next ask will do.
		}
	}
	// The engine has answered once: the step shown is the right one.
	let ready = $state(false);
	onMount(() => {
		const left = app.importScreen === 'left';
		app.importScreen = 'open';
		load().then(() => {
			ready = true;
			// A copy under way, or waiting for its card, is where the window
			// opens; a look left for another page is gone back to.
			if (im && (held || (left && im.kind === 'plan' && im.plan && !im.error))) {
				choosing = false;
				if (im.profile) profile = im.profile;
				// What was given before the window closed goes on with it.
				redates = im.redates ?? [];
				choice = im.choice ?? null;
				bringBack = im.bring_back ?? [];
				datesFrom = im.dating ?? {};
			}
		});
		// The cards come and go: one put in while the window is open, the
		// one taken out put back.
		const unwatch = watchCards();
		getLibrary().then((l) => (disk = l), () => {});
		let t: ReturnType<typeof setTimeout>;
		let gone = false;
		const loop = async () => {
			if (im?.running) await load();
			if (!gone) t = setTimeout(loop, 1000);
		};
		t = setTimeout(loop, 1000);
		return () => {
			gone = true;
			clearTimeout(t);
			unwatch();
			app.importScreen = held || view === 'plan' ? 'left' : null;
		};
	});

	// What came in is in the sidebar's counts and years at once, and its
	// last photos at the end.
	let latest = $state<GridPhoto[]>([]);
	$effect(() => {
		if (view === 'done' || view === 'stopped') {
			refresh();
			getImported().then((l) => (latest = l), () => {});
		}
	});
	// During the copy, the last photos in, as a download shows them: read
	// again when the library moved, at most every 5 s, never while it rests.
	$effect(() => {
		if (view !== 'copying') return;
		const show = throttled(() => getImported().then((l) => (latest = l), () => {}), 5000);
		$effect(() => {
			void app.libraryMoved;
			untrack(show);
		});
		return show.stop;
	});

	// The card put back in: the look or the copy carries on by itself. What
	// is in already is found by content and not copied again.
	let restarting = false;
	$effect(() => {
		if (!restarting && view === 'taken-out' && im?.dir && im.profile && cards.some((c) => c.path === im?.dir)) {
			restarting = true;
			carryOn().finally(() => (restarting = false));
		}
	});
	// The engine keeps what was asked, and runs it again.
	const carryOn = () => start(againImport);

	// Why the engine did not take what was asked: a name it cannot use.
	let refused = $state('');
	async function start(call: () => Promise<ImportState>, keep?: ImportPlan) {
		kept = keep;
		refused = '';
		choosing = false;
		// A run measures its own pace, not the last one's.
		forget('import');
		try {
			im = await call();
		} catch (e) {
			// A second click while the first one runs: that run is the one shown.
			if (e instanceof ApiError && e.status === 409) return load();
			refused = e instanceof ApiError && e.status === 400 ? text.badProfile : e instanceof ApiError && e.status === 422 ? text.profileCase : '';
			im = { running: false, n: 0, of: 0, done: 0, total: 0, moved: 0, bytes: 0, error: (e as Error).message };
		}
	}
	// The room left, read at each start: the last import took some.
	const readDisk = () => getLibrary().then((l) => (disk = l), () => {});
	// A card comes in at once, each group as its kind says, like the command
	// line; what stayed out is shown at the end (J1–J3). A folder chosen
	// (look) is read first and copied only on the person's word (I2–I4): it
	// may be a whole library, years of photos.
	function bringIn(dir: string, look = false) {
		if (!profile) return;
		redates = [];
		link = false;
		choice = null;
		bringBack = [];
		datesFrom = {};
		readDisk();
		start(() => (look ? planImport : startImport)({ dir, profile }));
	}
	// After it: the look at the folder, to pick from a group left out, bring
	// back what was deleted, or give dates; the copy that follows adds them.
	function lookAt(group: string | null, dates = false) {
		readDisk();
		picking = group;
		dating = dates;
		start(() => planImport(asking()));
	}

	// Dates given to photos a reset clock dated wrong (I3b): kept here
	// until the copy, and looked at again with them, which reads nothing
	// twice.
	let redates = $state<Redate[]>([]);
	let dating = $state(false);
	// Photos deleted from the library come in again only when ticked, by
	// name, or all.
	let bringBack = $state<string[]>([]);
	function back(name: string) {
		bringBack = bringBack.includes(name) ? bringBack.filter((n) => n !== name) : [...bringBack, name];
		lookAgain();
	}
	function backAll(on: boolean) {
		bringBack = on ? [BRING_ALL_BACK] : [];
		lookAgain();
	}

	// What the person has said so far, for the next look or the copy.
	const asking = (): ImportAsk => ({ dir: im!.dir!, profile: im!.profile || profile, redates, choice, bring_back: bringBack, dating: datesFrom });
	const lookAgain = () => start(() => planImport({ ...asking(), recount: true }), plan);

	// Which of the folder's groups come in (I4), and the photos picked from
	// one that stays out (I5): null, each as its kind says. A change is
	// counted by the engine from the look before, at once.
	let choice = $state<Choice | null>(null);
	let picking = $state<string | null>(null);
	function rechoose(next: Choice) {
		choice = next;
		lookAgain();
	}
	const without = (list: string[], s: string) => list.filter((x) => x !== s);
	// A group that comes in by its kind is ticked out; any other is ticked
	// in, and back to what its kind brings: an app's only copies, say.
	function tick(g: ImportGroup) {
		const c = choice ?? { out: [], in: [], pick: [] };
		const whole = g.kind === 'photos' || g.kind === 'unsure';
		rechoose({
			...c,
			pick: c.pick.filter((p) => groupOf.get(p) !== g.folder),
			in: g.in || whole ? without(c.in, g.folder) : [...c.in, g.folder],
			out: g.in && whole ? [...c.out, g.folder] : without(c.out, g.folder)
		});
	}
	// Each file's group, by its path: a folder may hold a hundred thousand.
	const groupOf = $derived(new Map((plan?.files ?? []).map((f) => [f.path, f.group])));
	// What would come in, as the engine says.
	const coming = $derived((plan?.files ?? []).filter((f) => f.in));
	// Of each group, how many come in.
	const comingIn = $derived(coming.reduce((m, f) => m.set(f.group, (m.get(f.group) ?? 0) + 1), new Map<string, number>()));
	// A folder's photos looked at, and back: the list where it was, the
	// keyboard on the folder it was left from.
	let listAt = 0;
	const scroller = () => document.querySelector<HTMLElement>('.page');
	async function see(folder: string, from: HTMLElement) {
		listAt = from.closest('.page')?.scrollTop ?? 0;
		picking = folder;
		await drawn();
		scroller()?.scrollTo(0, 0);
	}
	async function backToFolders() {
		const folder = picking;
		picking = null;
		await drawn();
		scroller()?.scrollTo(0, listAt);
		document.querySelector<HTMLElement>(`[data-folder="${CSS.escape(folder ?? '')}"]`)?.focus({ preventScroll: true });
	}
	// Picked from a group: those, and nothing else of it.
	function pick(g: string, paths: string[]) {
		const c = choice ?? { out: [], in: [], pick: [] };
		const others = c.pick.filter((p) => groupOf.get(p) !== g);
		backToFolders();
		rechoose({ ...c, pick: [...others, ...paths], out: [...without(c.out, g), g] });
	}
	// Where each folder's photos with no camera's date take theirs from, as
	// chosen in its row; the engine proposes the rest.
	let datesFrom = $state<Record<string, string>>({});
	let datesMenu = $state<{ group: ImportGroup; anchor: Element } | null>(null);
	let oneDate = $state<{ group: ImportGroup; when: string } | null>(null);
	function dateBy(g: ImportGroup, from: string) {
		datesFrom = { ...datesFrom, [g.folder]: from };
		lookAgain();
	}
	const days = (o: GroupDating['options'][number]) =>
		o.year ? text.yearDayUnknown(o.first.slice(0, 4)) : takenSpan(new Date(o.first), new Date(o.last));
	/** The days a source gives a group's photos, and how many of them when not all. */
	function daysOf(d: GroupDating, o: GroupDating['options'][number]) {
		return o.photos < d.undated ? `${days(o)} · ${text.ofTotal(o.photos, d.undated)}` : days(o);
	}
	/** What the row says: the source, and its days in grey. */
	function datesSaid(d: GroupDating): [string, string] {
		const o = d.options.find((o) => o.from === d.from);
		if (o) return [text.dateFrom[o.from], days(o)];
		return d.from === 'none' ? [text.dateFrom.none, ''] : [text.dateForAllSet, takenSpan(new Date(d.from), new Date(d.from))];
	}
	const datesItems = (g: ImportGroup, d: GroupDating): MenuItem[] => {
		const given = d.from !== 'none' && !d.options.some((o) => o.from === d.from);
		return [
			...d.options.map((o) => ({ label: text.dateFrom[o.from], trailing: daysOf(d, o), check: d.from === o.from, run: () => dateBy(g, o.from) })),
			{
				label: text.dateForAll,
				check: given,
				run: () => void (oneDate = { group: g, when: (given ? d.from : (d.options[0]?.first ?? localNow())).slice(0, 10) + 'T12:00' })
			},
			{ label: text.dateFrom.none, check: d.from === 'none', run: () => dateBy(g, 'none') }
		];
	};
	// What comes in of it with no camera's date: its dates are to look at.
	const asks = (g: ImportGroup) => !!g.dating && (g.in || comingIn.has(g.folder));
	const undated = $derived(coming.filter((f) => f.undated).length);
	const total = (g: ImportGroup) => g.photos + g.videos;
	/** What a folder's row says of it, in words, under its name; its undated ones apart. */
	const about = (g: ImportGroup) => {
		if (g.kind === 'project') return text.whyProject(g.mark ?? '');
		if (g.kind === 'previews') return text.whyPreviews(g.mark ?? '');
		if (g.dating && g.dating.undated >= total(g)) return '';
		const what = g.mark ? text.appLibrary(g.mark) : '';
		return [
			g.first && g.last ? text.takenDays(what, takenSpan(new Date(g.first), new Date(g.last))) : what,
			g.only_here ? text.onlyPreviews(g.only_here) : '',
			g.in_library ? text.nInLibrary(g.in_library) : '',
			text.appKeeps[g.mark ?? '']
		]
			.filter(Boolean)
			.join(' · ');
	};
	// The first folder whose dates are to look at brought in view, and all of them lit once.
	let folders = $state<HTMLElement>();
	function showUndated() {
		const cell = folders?.querySelector<HTMLElement>('.from');
		cell?.scrollIntoView({ block: 'nearest', behavior: ms('motion-base') ? 'smooth' : 'auto' });
		cell?.focus({ preventScroll: true });
		lit = true;
	}
	let lit = $state(false);
	// The room a folder's path has, in characters of its fixed-width font: its
	// column's width by ten of them, measured.
	let nameWidth = $state(0);
	let tenChars = $state(0);
	const pathRoom = $derived(tenChars ? Math.floor((nameWidth * 10) / tenChars) : Infinity);
	/** Its labels, a colour for each thing and never one for two: photos and videos as in the disk's legend, an app's library, what stays out. */
	const kinds = (g: ImportGroup): { label: string; tone: 'photos' | 'videos' | 'app' | 'neutral' }[] =>
		g.kind === 'project' || g.kind === 'previews'
			? [{ label: text.groupKind[g.kind], tone: 'neutral' }]
			: g.mark
				? [{ label: g.mark, tone: 'app' }]
				: [
						...(g.photos || !g.videos ? [{ label: text.groupKind.photos, tone: 'photos' as const }] : []),
						...(g.videos ? [{ label: text.groupKind.videos, tone: 'videos' as const }] : [])
					];
	// The page's width decides the summary's shape: the panel under the list;
	// narrow margins.
	let pageWidth = $state(0);
	let pageHeight = $state(0);
	let panelHeight = $state(0);
	const stacked = $derived(pageWidth < 845);
	const tight = $derived(pageWidth < 1025);
	function give(names: string[], when: string) {
		// A photo given a date again keeps only the last.
		const others = redates
			.map((r) => ({ ...r, names: r.names.filter((n) => !names.includes(n)) }))
			.filter((r) => r.names.length > 0);
		redates = [...others, { names, when }];
		dating = false;
		lookAgain();
	}
	async function chooseFolder() {
		const picked = await window.shell?.chooseFolder();
		if (picked) bringIn(picked, true);
	}
	// A takeout downloaded by hand: its zips, unpacked and filed as a
	// download's; the end is shown as a copy's.
	async function chooseZips() {
		const zips = await window.shell?.chooseZips();
		if (zips?.length && profile) start(() => startTakeout(zips, profile));
	}

	// Hard links rather than copies: asked each time, copy unless said.
	let link = $state(false);
	// The years opened to show their months.
	let opened = $state(new Set<string>());
	function toggle(year: string) {
		const next = new Set(opened);
		if (!next.delete(year)) next.add(year);
		opened = next;
	}
	// What is in of a year, from its months filed.
	const filedIn = (filed: Filed, year: string) => Object.values(filed[year] ?? {}).reduce((n, k) => n + k, 0);
	const counts = (c: { photos: number; videos: number }) =>
		`${c.photos ? c.photos.toLocaleString('en') : '—'}${c.videos ? ` · ${c.videos.toLocaleString('en')}` : ''}`;
	const linking = $derived(link && !!im?.canLink);
	// From the words that say there is no space: picked, and in view.
	let linkCard = $state<HTMLElement>();
	let actions = $state<HTMLElement>();
	async function chooseLink() {
		link = true;
		await drawn();
		linkCard?.querySelector('input')?.focus({ preventScroll: true });
		// The buttons pinned at the foot may cover it, and it counts as seen.
		const under = linkCard && actions ? linkCard.getBoundingClientRect().bottom - actions.getBoundingClientRect().top : 0;
		if (under > 0) actions?.closest('.page')?.scrollBy({ top: under, behavior: ms('motion-base') ? 'smooth' : 'auto' });
	}
	const fits = $derived(!plan || !disk.total || plan.bytes <= disk.free);
	const short = $derived(!fits && !linking);
	// What fills the disk, each kind's bytes.
	const stored = $derived.by(() => {
		const { free, total = 0, photos = 0, raw = 0, videos = 0 } = disk;
		const other = Math.max(0, total - free - photos - raw - videos);
		return Object.entries({ photos, raw, videos, other }).filter(([, n]) => n > 0) as [keyof typeof text.stored, number][];
	});
	// The room this import takes of the disk, as drawn: the bar and the number
	// under it are read from it, and move as one. Not at the first look.
	const takes = new Tween(0);
	let roomDrawn = false;
	$effect(() => {
		if (!plan || !disk.total) return;
		takes.set(linking ? 0 : Math.min(plan.bytes, disk.free), { duration: roomDrawn ? ms('motion-ambient') : 0, easing: curve('ease-out') });
		roomDrawn = true;
	});
	// What the photos bring from the app they were kept in: hearts, archived.
	const carried = $derived(plan ? text.importCarriedList(plan) : []);
	// The copy's speed and time left, as a download's are measured.
	const run = $derived(im?.running && im.kind !== 'plan' ? pace('import', im.moved, im.bytes) : null);
	const fileShare = $derived(im && im.total > 0 ? im.done / im.total : 0);
	// A takeout's parts are of every size: its bar is their bytes, not their count.
	const takeout = $derived(im?.kind === 'takeout');
	const counted = $derived(im && im.of > 0 ? (im.n - 1 + fileShare) / im.of : 0);
	const catalog = $derived(im?.stage === 'catalog');
	const comparing = $derived(im?.stage === 'compare');
	// A look's one bar: an app's records its first third; the rest halved between its previews compared and the files read, or all the files' when none are, as that is known only once they are.
	const looking = $derived.by(() => {
		if (!im) return 0;
		if (catalog) return im.n / im.of / 3;
		const from = im.catalogued ? 1 / 3 : 0;
		if (comparing) return from + ((im.n / im.of) * (1 - from)) / 2;
		const reading = im.compared ? from + (1 - from) / 2 : from;
		return reading + counted * (1 - reading);
	});
	// The pictures compared are counted on in two runs, their total growing with the second: the bar stays where it got to.
	let lookedMost = $state(0);
	$effect(() => {
		const now = view === 'reading' ? looking : 0;
		if (now === 0 || now > untrack(() => lookedMost)) lookedMost = now;
	});
	const looked = $derived(Math.max(looking, lookedMost));
	// The photos are in; what their app kept beside them is copied last, its files counted apart.
	const finishing = $derived(im?.stage === 'keep');
	const share = $derived(finishing ? 1 : takeout ? (im!.bytes > 0 ? im!.moved / im!.bytes : 0) : looked);
</script>

<!-- J2, J3: the years filed so far, newest first, photos and videos apart
     (raw files among the photos, as the numbers count them); done, each
     with its check. -->
{#snippet filedYears(done: boolean)}
	{@const filed = im?.filed ?? {}}
	{@const years = Object.keys(filed).sort((x, y) => (y || '0').localeCompare(x || '0'))}
	{#if years.length > 0}
		<YearsPanel
			title={text.whosePhotos(im?.profile || profile)}
			legend={[text.kindPhotos(0), text.kindVideos(0)]}
			spacer={done}
		>
			{#each years as y (y)}
				{@const videos = im?.filedVideos?.[y] ?? 0}
				<div class="year">
					<span class="folder"><Icon name="folder" size={18} /></span>
					<span class="name">{y || text.noDate}</span>
					<span class="count n" class:done>{(filedIn(filed, y) - videos).toLocaleString('en')}</span>
					<span class="count n" class:done>{videos.toLocaleString('en')}</span>
					{#if done}<span class="state"><Icon name="check-circle" size={18} /></span>{/if}
				</div>
			{/each}
		</YearsPanel>
	{/if}
{/snippet}

<!-- The years, newest first; a year opened shows its months below it. -->
{#snippet byYear(years: ImportPlan['years'])}
	<!-- With no year to show, dates are still given: to photos already in the library, or given wrong before. -->
	{#if years.length > 0 || coming.length > 0}
		<div class="title">
			{#if years.length > 0}<h2>{text.byYear}</h2>{/if}
			<!-- A camera whose clock was reset: its photos given their day before the copy. -->
			<span class="muted">
				{#if redates.length > 0}{text.datesGiven(redates.reduce((n, r) => n + r.names.length, 0))}{/if}
				<button class="link" onclick={() => (dating = true)}>{text.anyDatesWrong}</button>
			</span>
		</div>
	{/if}
	{#if years.length > 0}
		<div class="table">
			<div class="th"><span class="grow">{text.colYear}</span><span>{text.byYearImportLegend}</span></div>
			{#each years as y (y.year)}
				{@const open = opened.has(y.year)}
				<button class="row year" class:open disabled={!y.months?.length} onclick={() => toggle(y.year)}>
					<span class="name">{y.year || text.noDate}</span>
					<span class="grow chev">{#if y.months?.length}<Icon name="chevron-right" size={12} />{/if}</span>
					<span class="count">{counts(y)}</span>
				</button>
				{#if open}
					{#each y.months ?? [] as m (m.month)}
						<div class="row month">
							<span class="grow">{text.monthNames[m.month - 1]}</span>
							<span class="count">{counts(m)}</span>
						</div>
					{/each}
				{/if}
			{/each}
		</div>
	{/if}
{/snippet}

<!-- A folder: its name, what it is and how many on the first line; what is said of
     it on the second; on a third, what can be done: where its dates come from, a look. -->
{#snippet folder(g: ImportGroup)}
	{@const some = g.in ? 0 : (comingIn.get(g.folder) ?? 0)}
	{@const path = g.folder === '.' ? name : g.folder}
	{@const said = about(g)}
	<div class="row group" class:stays={!g.in && !some}>
		<button class="box" role="checkbox" aria-checked={some ? 'mixed' : g.in} aria-label={path} onclick={() => tick(g)}><Check on={g.in} some={some > 0} /></button>
		<span class="mono path" title={path}>{shortPath(path, pathRoom)}</span>
		<span class="kind">{#each kinds(g) as k (k.label)}<Pill tone={k.tone}>{k.label}</Pill>{/each}</span>
		<span class="n count">{some ? `${some.toLocaleString('en')} / ` : ''}{total(g).toLocaleString('en')}</span>
		<p class="about">{said}{#if g.dating}{said ? ' · ' : ''}<span class="missing"><Icon name="calendar-x" size={14} />{text.nUndated(g.dating.undated)}</span>{/if}</p>
		{#if !g.in || g.dating}
			<div class="acts">
				{#if g.dating && asks(g)}
					{@const [from, day] = datesSaid(g.dating)}
					<button
						class="from"
						class:lit
						aria-haspopup="menu"
						aria-expanded={datesMenu?.group.folder === g.folder}
						onanimationend={() => (lit = false)}
						onclick={(e) => (datesMenu = datesMenu ? null : { group: g, anchor: e.currentTarget })}
						>{from}{#if day}<span>· {day}</span>{/if}<Icon name="chevron-down" size={12} /></button
					>
				{/if}
				<button class="link" data-folder={g.folder} onclick={(e) => see(g.folder, e.currentTarget)}>{g.in ? text.seePhotos(g.photos, g.videos) : text.choosePhotosInside}</button>
			</div>
		{/if}
	</div>
{/snippet}

<!-- A plan looked at again takes no click until the new one comes: it would be lost. -->
<div class="page" bind:offsetWidth={pageWidth} bind:offsetHeight={pageHeight} inert={!!im?.running && !!kept}>
	<!-- Nothing until the engine has said where the import is: never the
	     choice shown a moment before the copy under way. Then each step
	     gives way to the next in place. -->
	{#if !ready}<Skeleton label={text.readingImport} />
	{:else}{#key `${view}/${picking ?? ''}/${dating}`}<div class="step" in:swap out:swap={{ leaving: true }}>
	{#if view === 'choose'}
		<!-- J1: the library the photos go to, then a card or a folder, brought in at once. -->
		<h1>{text.importChoose}</h1>
		<!-- One grid: the buttons share one width and one edge. -->
		<div class="sources">
			{#each cards as c (c.path)}
				<span class="tile"><Icon name="sd-card" size={22} /></span>
				<span class="what" in:swap><b>{c.name}</b><small class="mono">{c.path}</small></span>
				<span class="act" in:swap><PrimaryButton onclick={() => (pending = c.path)}>{text.bringIn}</PrimaryButton></span>
			{:else}
				<!-- The row a card takes when it comes, of the same height. -->
				<span class="tile"><Icon name="sd-card" size={22} /></span>
				<span class="what" in:swap><b>{text.sourceCard}</b><small>{text.insertCard}</small></span>
				<span class="act"></span>
			{/each}
			<span class="tile"><Icon name="folder" size={22} /></span>
			<span class="what"><b>{text.anotherFolder}</b></span>
			<!-- The system's own window picks the folder: the desktop app has it, a browser does not. -->
			<span class="act"
				><SecondaryButton disabled={!window.shell} onclick={() => (pending = FOLDER)}>{text.chooseFolder}</SecondaryButton></span
			>
		</div>
	{:else if view === 'reading' && im}
		<!-- I2: every file read once, to know it; nothing copied yet. -->
		<Pill tone="accent"><span class="spin"><Icon name="arrow-repeat" /></span>{name}</Pill>
		<h1>{text.importReadingTitle}</h1>
		<p class="lead">{text.importReadingLead}</p>
		<div class="progress"><b style:width="{share * 100}%"></b></div>
		<!-- One number, the bar's, in every phase of a look. -->
		{#if im.of > 0}<div class="numbers"><div><b>{Math.floor(share * 100)}%</b></div></div>{/if}
		<div class="actions"><SecondaryButton onclick={() => stop(true)}>{text.importStop}</SecondaryButton></div>
	{:else if view === 'plan' && plan && im && picking !== null && plan.groups.some((g) => g.folder === picking)}
		<ImportPick
			group={plan.groups.find((g) => g.folder === picking)!}
			files={plan.files}
			onpick={(paths) => pick(picking!, paths)}
			onback={backToFolders}
		/>
	{:else if view === 'plan' && plan && im && dating}
		<ImportDates files={coming} {redates} onuse={give} onback={() => (dating = false)} />
	{:else if view === 'plan' && plan && im}
		<!-- Some left out on a guess: an estimate, the copy reads them and may bring them. -->
		{@const estimated = (plan.estimated ?? 0) > 0}
		<!-- Nothing new, dates given aside: the copy may still find some. -->
		{@const notYet = estimated && plan.photos + plan.videos === 0 && plan.outcome !== 'redated'}
		<!-- I3: what comes in, folder by folder and by year, beside what happens. -->
		<div class="plan" class:stacked class:tight>
			<header class="head">
				<Pill tone="accent">{name}</Pill>
				<h1>{plan.photos + plan.videos > 0
					? (estimated ? text.toCopyEstimated : text.toCopy)(plan.photos, plan.videos)
					: notYet
						? text.nothingYet
						: plan.outcome === 'left-out'
							? text.nothingSelected
							: text.importNothingNew}</h1>
				<!-- How it ends, as the engine says it, for this screen and the command line alike. -->
				<!-- One lead: how it ends, then, when it is an estimate, that the copy checks. -->
				{#if plan.outcome !== 'new' || estimated}
					<p class="lead">
						{#if notYet}{text.nothingYetLead}
						{:else}
							{plan.outcome !== 'new' ? text.planLead[plan.outcome](plan) : ''}
							{estimated ? text.toCopyEstimatedLead : ''}
						{/if}
					</p>
				{/if}
			</header>
			<div class="both">
			<section class="main">
				{#if plan.deleted + plan.brought_back > 0}
					{@const deletedAll = plan.deleted + plan.brought_back}
					<!-- The card still holds what was deleted from the library: it stays out
					     unless ticked back, one by its path or all. A ticked one keeps its
					     place among those left out. -->
					{@const all = bringBack.includes(BRING_ALL_BACK)}
					{@const named = [...new Set([...bringBack.filter((n) => n !== BRING_ALL_BACK), ...(plan.deleted_names ?? [])])].sort()}
					<h2>{text.deletedHead(deletedAll)}</h2>
					<div class="table">
						<button class="th" role="checkbox" aria-checked={all} onclick={() => backAll(!all)}><Check on={all} /><span class="grow">{text.bringAllBack}</span></button>
						{#each named as n (n)}
							{@const on = bringBack.includes(n)}
							<button class="row" role="checkbox" aria-checked={on} onclick={() => back(n)}><Check {on} /><span class="grow mono">{n}</span></button>
						{/each}
						{#if plan.deleted_more}<div class="row"><span class="grow muted">{text.othersMore(plan.deleted_more)}</span></div>{/if}
					</div>
				{/if}
				{#if plan.groups.length > 0}
					<!-- I4: one row per group, with why; a project is one row, not its folders. -->
					<div class="table folders" bind:this={folders}>
						<div class="th">
							<span class="name" bind:clientWidth={nameWidth}>{text.colFolder}<span class="mono ten" aria-hidden="true" bind:clientWidth={tenChars}>0000000000</span></span>
							<span class="kind">{text.colWhat}</span>
							<span class="n">{text.colFiles}</span>
						</div>
						{#each plan.groups as g (g.folder)}{@render folder(g)}{/each}
					</div>
				{/if}
				{@render byYear(plan.years)}
				{#if plan.others.length > 0}
					<h2>{text.leftOut}</h2>
					<div class="table">
						<div class="th"><span class="grow">{text.leftOutLead}</span><span>{text.colFiles}</span></div>
						{#each plan.others as o (o.name)}
							<div class="row"><span class="grow mono">{o.name}</span><span class="count">{o.files.toLocaleString('en')} · {bytes(o.bytes)}</span></div>
						{/each}
						{#if plan.others_more}<div class="row"><span class="grow muted">{text.othersMore(plan.others_more)}</span></div>{/if}
					</div>
				{/if}
			</section>
			<!-- Taller than the window, it stops at its foot, not at its top: all of it is
			     reached. The page's padding counts in where it stops. -->
			<aside class="panel" bind:offsetHeight={panelHeight} style:top="calc(min(var(--space-16), {pageHeight - panelHeight}px - var(--space-16)) - var(--page-top))">
				<h2>{text.importSummary}</h2>
				<dl>
					<div><dt>{text.importSize}</dt><dd>{bytes(plan.bytes)}</dd></div>
					<div><dt>{text.importInto}</dt><dd>{im.profile || profile}</dd></div>
					{#if plan.replaced}<div><dt>{text.importReplaces(plan.replaced)}</dt><dd>{plan.replaced.toLocaleString('en')}</dd></div>{/if}
					{#each Object.entries(plan.shared ?? {}) as [person, n] (person)}<div><dt>{text.importShared(person)}</dt><dd>{n.toLocaleString('en')}</dd></div>{/each}
					{#if plan.in_library > 0}<div><dt>{text.importInLibrary}</dt><dd>{plan.in_library.toLocaleString('en')}</dd></div>{/if}
					{#if plan.missing_videos}<div title={plan.missing_videos.join(', ')}><dt>{text.importMissingVideos(plan.missing_videos.length)}</dt><dd>{plan.missing_videos.length.toLocaleString('en')}</dd></div>{/if}
					{#if plan.unreadable > 0}<div class="warn"><dt>{text.importUnreadable}</dt><dd>{plan.unreadable.toLocaleString('en')}</dd></div>{/if}
					{#if carried.length > 0}<div><dt>{text.importCarried}</dt><dd>{#each carried as c (c)}<span>{c}</span>{/each}</dd></div>{/if}
					{#if undated > 0}<div class="warn undated"><dt><button onclick={showUndated}>{text.pickUndated}</button></dt><dd><Icon name="calendar-x" size={14} />{undated.toLocaleString('en')}</dd></div>{/if}
				</dl>
				{#if disk.free || disk.total}
					<div class="disk">
						<h3 class:short>{text.freeOf(bytes(disk.free), disk.total ? bytes(disk.total) : '')}</h3>
						{#if disk.total}
							{@const total = disk.total}
							<div class="bar" aria-hidden="true">
								{#each stored as [what, n] (what)}<i class={what} style:width="{(n / total) * 100}%"></i>{/each}
								{#if takes.current > 0}<i class="takes" class:short style:width="{(takes.current / total) * 100}%"></i>{/if}
							</div>
							<ul>
								{#each stored as [what, n] (what)}<li><i class={what}></i><span>{text.stored[what]}</span><b>{bytes(n)}</b></li>{/each}
								{#if !linking && plan.bytes}<li><i class="takes" class:short></i><span>{text.importThis}</span><b>{bytes(plan.bytes)}</b></li>{/if}
								{#if !short}<li><i class="free"></i><span>{text.importFreeAfter}</span><b>{bytes(disk.free - takes.current)}</b></li>{/if}
							</ul>
						{/if}
					</div>
				{/if}
				{#snippet noSpace()}
					{#if short}<p class="problem"><Icon name="exclamation-triangle" size={16} /><span
							>{text.importNoSpace}
							{#if im?.canLink}<button class="link" type="button" onclick={chooseLink}>{text.importChooseLink}</button> {text.importOrFreeUp}{:else}{text.importFreeUp}{/if}</span
						></p>{/if}
				{/snippet}
				{#if im.canLink && plan.photos + plan.videos > 0}
					<!-- On the library's disk: a second name for each file instead of a copy. -->
					<fieldset class="how">
						<legend>{text.importHow}</legend>
						{@render noSpace()}
						<label class:on={!link}
							><input type="radio" bind:group={link} value={false} /><b>{text.importHowCopy}</b><span>{text.importHowCopyDesc(bytes(plan.bytes))}</span></label
						>
						<label class:on={link} bind:this={linkCard}
							><input type="radio" bind:group={link} value={true} /><b>{text.importHowLink}</b><span>{text.importHowLinkDesc}</span></label
						>
					</fieldset>
				{:else}{@render noSpace()}{/if}
				<div class="actions" bind:this={actions}>
					<PrimaryButton
						small
						disabled={(!fits && !linking) || (plan.outcome !== 'new' && plan.outcome !== 'redated' && !estimated)}
						onclick={() => start(() => startImport({ ...asking(), link: linking }))}>{text.bringIn}</PrimaryButton
					>
					<SecondaryButton small onclick={() => (choosing = true)}>{text.back}</SecondaryButton>
				</div>
			</aside>
			</div>
		</div>
	{:else if view === 'copying' && im}
		<!-- J2: each file copied and read back, one at a time; the years fill beside, as a download's. -->
		<div class="end">
			<div class="main">
				<Pill tone="accent"><span class="spin"><Icon name="arrow-repeat" /></span>{text.importBringing(name)}</Pill>
				<h1 class="hero">{finishing ? text.importFinishing : takeout ? text.importUnpacking : isCard ? text.importCopying : im.link ? text.importLinking : text.importCopyingFolder}</h1>
				{#if !takeout}<p class="lead">{im.link ? text.importHowLinkDesc : text.importCopyingLead}</p>{/if}
				<div class="progress"><b style:width="{share * 100}%"></b></div>
				<!-- Nothing counted while the folder is listed, before the first file. -->
				<div class="numbers">
					{#if im.of > 0}<div><b>{im.n.toLocaleString('en')}</b><span>{text.ofFiles(im.of.toLocaleString('en'))}</span></div>{/if}
					{#if im.bytes > 0}<div><b>{bytes(im.moved)}</b><span>{text.ofN(bytes(im.bytes))}</span></div>{/if}
					{#if run}<div><b>{text.aboutTime(roughly(run.left))}</b><span>{text.leftAtSpeed}</span></div>{/if}
				</div>
				<div class="actions"><SecondaryButton onclick={() => stop()}>{text.importStop}</SecondaryButton></div>
				{#if latest.length > 0 && Object.keys(im.filed ?? {}).length > 0}<Arrived label={text.importArrived} photos={latest} to={seen} />{/if}
			</div>
			{@render filedYears(false)}
		</div>
	{:else if view === 'taken-out' && im}
		<!-- I7: the card came out; put back, the copy carries on by itself. -->
		<h1>{text.importTakenOut(name)}</h1>
		<p class="lead">{im.kind === 'plan' ? text.importTakenOutReadingLead : text.importTakenOutLead}</p>
		{#if im.imported}
			<div class="numbers">
				<div><b>{im.imported.placed.toLocaleString('en')}</b><span>{text.importPlaced}</span></div>
			</div>
		{/if}
		<div class="actions">
			<!-- A card is found again by itself; a disk or a share, once back, is carried on from here. -->
			{#if !isCard}<PrimaryButton onclick={carryOn}>{text.continue}</PrimaryButton>{/if}
			<SecondaryButton onclick={() => stop()}
				>{im.kind === 'plan' ? text.importStop : text.importEndWithout}</SecondaryButton
			>
		</div>
	{:else if (view === 'done' || view === 'stopped') && im}
		<!-- J3: what came in, by kind and by year; what did not, each shown on asking. -->
		{@const done = im.imported}
		{@const placed = done?.placed ?? 0}
		<div class="end">
			<div class="main">
				<Pill tone={view === 'done' ? 'ok' : 'accent'}>{#if view === 'done'}<Icon name="check-circle" />{/if}{name}</Pill>
				<!-- How it ended, as the engine says it. -->
				{#if view === 'stopped'}
					<h1 class="hero">{text.importStopped}</h1>
					<p class="lead">{!placed ? text.importStoppedNothing : isCard ? text.importStoppedLead : text.importStoppedLeadFolder}</p>
				{:else if done && done.outcome !== 'new'}
					<h1 class="hero">{done.outcome === 'left-out' ? text.importStoppedNothing : text.importNothingNew}</h1>
					<!-- What was in already, or deleted, is counted below. -->
					{#if done.outcome !== 'known' && done.outcome !== 'deleted'}<p class="lead">{(text.doneLead[done.outcome as keyof typeof text.doneLead] ?? text.planLead[done.outcome])(done)}</p>{/if}
				{:else}
					<h1 class="hero">{text.imported}</h1>
				{/if}
				{#if done && placed > 0}
					{@const photos = done.placed - done.videos}
					<div class="numbers">
						{#if photos > 0}<div><b>{photos.toLocaleString('en')}</b><span>{text.kindPhotos(photos)}</span></div>{/if}
						{#if done.raw > 0}<div><b>{done.raw.toLocaleString('en')}</b><span>{text.kindRawOf}</span></div>{/if}
						{#if done.videos > 0}<div><b>{done.videos.toLocaleString('en')}</b><span>{text.kindVideos(done.videos)}</span></div>{/if}
						{#each Object.entries(done.shared ?? {}) as [person, n] (person)}<div><b>{n.toLocaleString('en')}</b><span>{text.importShared(person)}</span></div>{/each}
						{#if done.albums}<div><b>{done.albums.toLocaleString('en')}</b><span>{text.kindAlbums(done.albums)}</span></div>{/if}
						{#if done.guessed}<div><b>{done.guessed.toLocaleString('en')}</b><span>{text.kindEstimated(done.guessed)}</span></div>{/if}
						<div><b>{bytes(done.bytes)}</b><span>{text.onTheDisk}</span></div>
						{#if done.unreadable > 0}<div class="warn"><b>{done.unreadable.toLocaleString('en')}</b><span>{text.importUnreadable}</span></div>{/if}
					</div>
				{/if}
				<div class="actions">
					<!-- IM3: what it placed, on its own (IM2); nothing placed, the library. -->
					{#if placed > 0 && im.record}
						<PrimaryButton onclick={() => goto(seen)}>{text.seeLibrary}</PrimaryButton>
					{:else}
						<PrimaryButton onclick={() => goto('/library')}>{text.seeLibraryNow}</PrimaryButton>
					{/if}
					{#if done && placed > 0}<SecondaryButton onclick={() => lookAt(null, true)}>{text.anyDatesWrong}</SecondaryButton>{/if}
				</div>
				{#if done && placed > 0 && latest.length > 0}<Arrived label={text.importArrived} photos={latest} more={false} to={seen} />{/if}
				{#if done && ((done.left_out?.length ?? 0) > 0 || done.deleted > 0 || done.in_library > 0)}
					<div class="out">
						<span class="outhead">{text.notCopied}</span>
						<div>
							{#each done.left_out ?? [] as g (g.folder)}
								<div class="outrow">
									<b>{text.itemsCount(g.files)}</b><span>{text.outIn(g.folder === '.' ? name : g.folder, g.kind, g.mark)}</span>
									<button class="link" onclick={() => lookAt(g.folder)}>{text.show}</button>
								</div>
							{/each}
							{#if done.deleted > 0}
								<div class="outrow">
									<b>{text.itemsCount(done.deleted)}</b><span>{text.youDeleted}</span>
									<button class="link" onclick={() => lookAt(null)}>{text.show}</button>
								</div>
							{/if}
							{#if done.in_library > 0}
								<div class="outrow">
									<b>{text.itemsCount(done.in_library)}</b><span>{text.importInLibrary}</span>
									<button class="link" onclick={() => lookAt(null)}>{text.show}</button>
								</div>
							{/if}
						</div>
					</div>
				{/if}
			</div>
			{@render filedYears(true)}
		</div>
	{:else if im}
		{@const why =
			im.problem === 'no-space'
				? text.importNoRoom
				: im.problem === 'no-link'
					? text.importNoLink
				: im.problem === 'busy'
					? text.importBusy
					: im.problem === 'library-gone'
						? text.libraryGone
						: im.problem === 'no-photos'
							? text.noGooglePhotos
							: im.problem === 'not-a-part'
								? text.notAPart(im.name ?? '')
								: im.problem === 'damaged'
									? text.damagedZip(im.name ?? '')
									: im.problem === 'unknown-name'
										? text.fileNotFound(im.name ?? '')
										: im.problem === 'ambiguous-name'
											? text.sameName(im.name ?? '')
											: im.problem === 'no-permission'
												? text.noPermission
												: refused || text.importAgain}
		<Pill tone="err">{name}</Pill>
		<h1>{text.importFailed}</h1>
		<p class="lead">{why}</p>
		<div class="actions"><PrimaryButton onclick={() => (choosing = true)}>{text.retry}</PrimaryButton></div>
	{/if}
	</div>{/key}{/if}
<!-- Outside the step: its cross-fade would hold the dialog in its box. -->
{#if pending !== null}
	<AskWhose title={text.importInto} onpick={whose} oncancel={() => (pending = null)} />
{/if}
</div>

{#if datesMenu?.group.dating}
	<Menu items={datesItems(datesMenu.group, datesMenu.group.dating)} anchor={datesMenu.anchor} pulldown grow onclose={() => (datesMenu = null)} />
{/if}
{#if oneDate}
	{@const { group } = oneDate}
	<Dialog title={text.dateForAllOf(group.folder === '.' ? name : group.folder)} oncancel={() => (oneDate = null)}>
		<!-- A day: one hour for them all says nothing. -->
		<DatePicker bind:value={oneDate.when} time={false} />
		{#snippet actions()}
			<SecondaryButton onclick={() => (oneDate = null)}>{text.cancel}</SecondaryButton>
			<PrimaryButton
				onclick={() => {
					// Read before it closes: its group goes with it.
					const { group, when } = oneDate!;
					oneDate = null;
					dateBy(group, when + ':00Z');
				}}>{text.useThisDate}</PrimaryButton
			>
		{/snippet}
	</Dialog>
{/if}

<style>
	/* The steps overlap in one cell while one gives way to the next. */
	.page {
		height: 100%;
		overflow-y: auto;
		display: grid;
		grid-template: minmax(100%, max-content) / 100%;
		/* Its padding, for what sticks to its edges in ImportPick. */
		--page-top: var(--space-64);
		--page-foot: var(--space-40);
		padding: var(--page-top) var(--space-40) var(--page-foot);
	}
	.step {
		grid-area: 1 / 1;
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-16);
	}
	/* The page scrolls whole, its scrollbar at the window's edge; what is
	   read stays a column a line can be followed across. Picking dates
	   takes more: the photos and the panel beside them. */
	.step > :global(*) {
		max-width: var(--size-import-column);
	}
	/* The end: the column beside the years, as at the end of a download (J3, A4). */
	.step > .end {
		max-width: none;
		width: 100%;
		flex: 1;
		min-height: 0;
		display: flex;
		align-items: flex-start;
		gap: var(--space-40);
	}
	.main {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-16);
	}
	.hero {
		font-size: var(--text-hero);
		letter-spacing: var(--tracking-hero);
		line-height: 1.05;
	}
	.out {
		width: 100%;
		display: flex;
		flex-direction: column;
		gap: var(--space-12);
		margin-top: var(--space-8);
	}
	.outhead {
		font-size: var(--text-callout);
		color: var(--muted);
	}
	.outrow {
		height: var(--size-list-line);
		display: flex;
		align-items: center;
		gap: var(--space-12);
		border-bottom: var(--size-hairline) solid var(--line);
	}
	.outrow b {
		font-weight: var(--weight-medium);
		color: var(--fg);
	}
	.outrow span {
		flex: 1;
		color: var(--muted);
	}
	.outrow .link {
		font-size: var(--text-callout);
	}
	.step > :global(.dates) {
		max-width: var(--size-import-wide);
	}
	h1 {
		font-size: var(--text-display);
		font-weight: var(--weight-bold);
		color: var(--fg);
	}
	.lead {
		max-width: var(--size-lead);
		color: var(--muted);
	}
	.spin {
		display: grid;
	}
	.sources {
		width: 100%;
		margin-top: var(--space-8);
		display: grid;
		grid-template-columns: auto 1fr auto;
		border-top: var(--size-hairline) solid var(--line);
	}
	/* The space between the columns inside the cells: a gap would break each row's line. */
	.sources .what,
	.sources .act {
		padding-left: var(--space-16);
	}
	.sources > * {
		padding: var(--space-16) 0;
		display: flex;
		align-items: center;
		border-bottom: var(--size-hairline) solid var(--line);
	}
	.sources .tile :global(svg) {
		width: var(--size-icon-tile);
		height: var(--size-icon-tile);
		padding: calc((var(--size-icon-tile) - var(--size-icon-lg)) / 2);
		box-sizing: border-box;
		border-radius: var(--radius-10);
		background: var(--accent-soft);
		color: var(--accent);
	}
	.sources .what {
		min-width: 0;
		flex-direction: column;
		align-items: stretch;
		justify-content: center;
		gap: var(--space-2);
	}
	.sources .what b {
		font-size: var(--text-title-3);
		font-weight: var(--weight-semibold);
		color: var(--fg);
	}
	.sources .what small {
		font-size: var(--text-callout);
		color: var(--muted);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.act :global(button) {
		width: 100%;
	}
	/* No card yet: the room its button will take. */
	.act:empty::before {
		content: '';
		height: var(--size-list-line);
	}
	.numbers {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-16) var(--space-40);
	}
	.numbers b {
		display: block;
		font-size: var(--text-title-1);
		font-weight: var(--weight-bold);
		color: var(--fg);
	}
	.numbers span {
		font-size: var(--text-callout);
		color: var(--muted);
	}
	.numbers .warn b {
		color: var(--warn);
	}
	/* A download's bar (A4). */
	.progress {
		width: 100%;
	}
	.how {
		width: 100%;
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
		border: 0;
		padding: 0;
	}
	.how legend {
		padding: 0;
		margin-bottom: var(--space-8);
		font-size: var(--text-callout);
		font-weight: var(--weight-semibold);
		color: var(--muted);
	}
	.how label {
		display: grid;
		grid-template-columns: auto 1fr;
		gap: var(--space-2) var(--space-12);
		padding: var(--space-8) var(--space-12);
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-8);
		cursor: pointer;
	}
	.how label.on {
		border-color: var(--accent);
	}
	.how input {
		grid-row: span 2;
		align-self: center;
		appearance: none;
		width: var(--size-icon-sm);
		height: var(--size-icon-sm);
		margin: 0;
		border: var(--size-stroke) solid var(--faint);
		border-radius: var(--radius-full);
	}
	.how input:checked {
		border: var(--space-4) solid var(--accent);
	}
	.how label b {
		color: var(--fg);
	}
	.how label span {
		color: var(--muted);
		font-size: var(--text-callout);
	}
	.actions {
		display: flex;
		gap: var(--space-12);
	}
	.problem {
		display: flex;
		align-items: center;
		gap: var(--space-8);
		color: var(--err);
		font-weight: var(--weight-semibold);
		text-wrap: balance;
	}
	.problem > :global(svg) {
		flex-shrink: 0;
	}
	.note {
		color: var(--muted);
	}
	.link {
		color: var(--accent);
		font-weight: var(--weight-semibold);
	}
	/* I3: the title over the folders, the years and what stays out, and beside
	   them what happens. The list takes the window's width, as Imports does, and
	   the page the margins of the pages that list. */
	.step > .plan {
		--out: 0px;
		max-width: none;
		width: calc(100% + 2 * var(--out));
		margin: calc(var(--space-32) - var(--page-top)) calc(-1 * var(--out)) 0;
	}
	.step > .plan.tight {
		--out: calc(var(--space-40) - var(--space-24));
		margin-top: calc(var(--space-24) - var(--page-top));
	}
	.plan {
		display: flex;
		flex-direction: column;
		gap: var(--space-24);
	}
	.head {
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
	}
	.tight .head h1 {
		font-size: var(--text-large-title);
		line-height: var(--lh-large-title);
	}
	.both {
		display: flex;
		align-items: flex-start;
		gap: var(--space-24);
	}
	.tight .both {
		gap: var(--space-16);
	}
	.both > .main {
		gap: var(--space-20);
	}
	.main .title,
	.both > .main > h2 {
		margin-bottom: calc(-1 * var(--space-8));
	}
	.title {
		display: flex;
		align-items: baseline;
		gap: var(--space-12);
		font-size: var(--text-callout);
	}
	.main h2,
	.panel h2 {
		font-size: var(--text-title-3);
		font-weight: var(--weight-semibold);
		color: var(--fg);
	}
	.panel h2 {
		font-size: var(--text-title-2);
		font-weight: var(--weight-bold);
	}
	.table {
		width: 100%;
		display: flex;
		flex-direction: column;
		border: var(--size-hairline) solid var(--line);
		border-radius: var(--radius-16);
		overflow: hidden;
	}
	.th,
	.row {
		display: flex;
		align-items: center;
		gap: var(--space-12);
		padding: 0 var(--space-16);
		border-bottom: var(--size-hairline) solid var(--line);
	}
	.th {
		min-height: var(--space-40);
		background: var(--soft);
		font-size: var(--text-subheadline);
		font-weight: var(--weight-semibold);
		letter-spacing: var(--tracking-caps);
		text-transform: uppercase;
		color: var(--muted);
	}
	.row {
		min-height: var(--size-list-line);
		color: var(--text);
	}
	.table > :last-child {
		border-bottom: 0;
	}
	.grow {
		flex: 1;
		min-width: 0;
	}
	.n {
		text-align: right;
	}
	.count {
		color: var(--muted);
		font-variant-numeric: tabular-nums;
	}
	.muted {
		color: var(--muted);
	}
	.mono {
		font-family: var(--font-mono);
		font-size: var(--text-callout);
		overflow-wrap: anywhere;
	}
	button.th,
	button.row {
		width: 100%;
		text-align: left;
	}
	button.row:not(:disabled):hover {
		background: var(--soft);
	}
	.year .name {
		font-variant-numeric: tabular-nums;
		font-weight: var(--weight-semibold);
		color: var(--fg);
	}
	.chev {
		display: flex;
		color: var(--muted);
	}
	.year.open .chev :global(svg) {
		transform: rotate(90deg);
	}
	.row.month {
		min-height: var(--size-list-subline);
		padding-left: var(--space-32);
		font-size: var(--text-callout);
		color: var(--muted);
	}
	/* The folders: every row built alike, on one left edge. What is said of one
	   has the row's whole width, under its label and its count. */
	.folders {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto auto;
		column-gap: var(--space-12);
	}
	.folders > * {
		grid-column: 1 / -1;
		display: grid;
		grid-template-columns: subgrid;
		row-gap: var(--space-4);
	}
	.folders .name {
		grid-column: 2;
	}
	.folders .kind {
		display: flex;
		gap: var(--space-4);
	}
	.group {
		padding-block: var(--space-12);
		font-size: var(--text-callout);
		line-height: var(--lh-callout);
	}
	.box {
		display: flex;
	}
	.path {
		/* The fixed-width face stands high beside the other. */
		padding-top: var(--space-2);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		color: var(--fg);
	}
	.about,
	.acts {
		grid-column: 2 / -1;
	}
	.about {
		color: var(--muted);
		text-wrap: pretty;
	}
	.missing {
		display: inline-flex;
		align-items: center;
		gap: var(--space-4);
		vertical-align: bottom;
		font-weight: var(--weight-semibold);
		white-space: nowrap;
		color: var(--warn);
	}
	.acts {
		display: flex;
		align-items: center;
		gap: var(--space-12);
		margin-top: var(--space-4);
	}
	.ten {
		position: absolute;
		visibility: hidden;
		letter-spacing: normal;
	}
	.from {
		height: var(--size-control-sm);
		display: flex;
		align-items: center;
		gap: var(--space-4);
		padding: 0 var(--control-pad-x-sm);
		border: var(--size-hairline) solid var(--border);
		border-radius: var(--radius-control-sm);
		background: var(--surface);
		color: var(--fg);
		white-space: nowrap;
	}
	.from > span {
		color: var(--muted);
	}
	.from:hover {
		background: var(--raised);
	}
	.from.lit {
		animation: lit var(--motion-ambient) var(--ease-out);
	}
	@keyframes lit {
		from {
			background: var(--warn);
			color: var(--bg);
		}
	}
	.group.stays .path {
		color: var(--muted);
	}
	.panel {
		width: var(--size-panel-editor);
		flex-shrink: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-16);
		padding: var(--space-16);
		border: var(--size-hairline) solid var(--line);
		border-radius: var(--radius-16);
		background: var(--surface);
		position: sticky;
	}
	.panel dl {
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
	}
	.panel dl div {
		display: flex;
		justify-content: space-between;
		gap: var(--space-16);
	}
	/* The engine's own words, a sentence's start here. */
	.panel dt::first-letter {
		text-transform: uppercase;
	}
	.panel dd {
		font-weight: var(--weight-semibold);
		color: var(--fg);
		text-align: right;
		font-variant-numeric: tabular-nums;
	}
	.panel dd > span {
		display: block;
	}
	.panel .warn dd,
	.panel .warn dt {
		color: var(--warn);
	}
	/* The whole line is pressed. */
	.undated {
		position: relative;
	}
	.undated button::after {
		content: '';
		position: absolute;
		inset: 0;
	}
	.undated:hover dt {
		text-decoration: underline;
	}
	.undated dd {
		display: flex;
		align-items: center;
		gap: var(--space-6);
	}
	/* The design system's Storage: a disk in blocks, one colour a kind, never a
	   progress. What is free is its empty part: outlined, or nobody sees it. */
	.disk {
		display: flex;
		flex-direction: column;
		gap: var(--space-8);
	}
	.disk h3 {
		font-size: var(--text-body);
		font-weight: var(--weight-semibold);
		color: var(--fg);
	}
	.bar {
		box-sizing: border-box;
		height: var(--size-storage-bar);
		display: flex;
		gap: var(--space-2);
		border: var(--size-hairline) solid var(--muted);
		border-radius: var(--radius-full);
		overflow: hidden;
	}
	.disk .photos {
		background: var(--storage-photos);
	}
	.disk .raw {
		background: var(--storage-raw);
	}
	.disk .videos {
		background: var(--storage-videos);
	}
	.disk .other {
		background: var(--storage-other);
	}
	/* Not there yet: striped and neutral, no kind of its own. */
	.disk .takes {
		--stripe: var(--muted);
		background: repeating-linear-gradient(135deg, var(--stripe) 0 var(--space-2), transparent 0 var(--space-4));
	}
	.disk .takes.short {
		--stripe: var(--err);
	}
	.disk h3.short {
		color: var(--err);
	}
	.disk ul {
		display: grid;
		grid-template-columns: auto auto;
		justify-content: space-between;
		gap: var(--space-4) var(--space-8);
		padding: 0;
		list-style: none;
		font-size: var(--text-callout);
		line-height: var(--lh-callout);
		white-space: nowrap;
	}
	.disk li {
		display: flex;
		align-items: center;
		gap: var(--space-4);
	}
	.disk li i {
		box-sizing: border-box;
		width: var(--size-dot);
		height: var(--size-dot);
		border-radius: var(--radius-full);
	}
	.disk li .free {
		border: var(--size-hairline) solid var(--muted);
	}
	.disk li span {
		flex: 1;
	}
	.disk li b {
		font-weight: var(--weight-semibold);
		color: var(--fg);
		font-variant-numeric: tabular-nums;
	}
	/* Always in reach: in a low window they stay at its foot, past the page's
	   padding, while the panel goes under it. */
	.panel .actions {
		position: sticky;
		bottom: calc(-1 * var(--page-foot));
		display: flex;
		gap: var(--space-8);
		margin-block: calc(-1 * var(--space-16));
		padding-block: var(--space-16);
		background: var(--surface);
	}
	.panel .actions > :global(:first-child) {
		flex: 1;
	}
	/* No room for both: the panel goes under the list. */
	.stacked .both {
		flex-direction: column;
	}
	.stacked .both > .main {
		width: 100%;
	}
	.stacked .panel {
		width: 100%;
		position: static;
	}
</style>
