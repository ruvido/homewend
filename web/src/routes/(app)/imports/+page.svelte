<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- IM1: every import, newest first: each account's takeouts on Google, the
     ones still prepared and those no longer there, and the folders, cards
     and app libraries brought in. A row opens what it placed (IM2). -->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { onMount, untrack } from 'svelte';
	import { flip } from 'svelte/animate';
	import { moving, reveal, swap } from '#lib/motion.js';
	import Icon from '#lib/components/Icon.svelte';
	import Menu, { folderItems, type MenuItem } from '#lib/components/Menu.svelte';
	import { app, signIn, sidebarOf, signInAgain, signingInAgain, startFailure, startJob } from '#lib/app.svelte.js';
	import { ApiError, folderOf, getImport, getImports, getTakeouts, readContents, type ImportRecord, type Takeout } from '#lib/api.js';
	import { clock, day } from '#lib/format.js';
	import { iconOf, recordName, seen, takeoutName } from '#lib/imports.js';
	import type { IconName } from '#lib/icons.js';
	import { urlOf } from '#lib/places.js';
	import { text } from '#lib/strings.js';
	import Skeleton from '#lib/components/Skeleton.svelte';
	import { part } from '#lib/job.js';

	const accounts = $derived(app.overview ? sidebarOf(app.overview).accounts : []);

	// What the engine keeps: every import, and the one running now.
	let records = $state<ImportRecord[] | null>(null);
	let running = $state('');
	const readRunning = () => getImport().then((s) => (running = s.running ? (s.record ?? '') : ''), () => {});
	// Read again as the library changes: an import running, a download.
	// Its counts on a large library cost: once in a while, not each second.
	let later: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		void app.libraryMoved;
		untrack(() => {
			readRunning();
			if (later) return;
			later = setTimeout(() => {
				later = undefined;
				getImports().then((l) => (records = l), () => (records ??= []));
			}, records === null ? 0 : 2000);
		});
	});

	// Each account's takeouts: Google's list, or, Google not answering, what
	// this computer knows of them, and why.
	let lists = $state<Record<string, Takeout[] | null>>({});
	let local = $state<Record<string, Takeout[]>>({});
	let failed = $state<Record<string, { line: string; signedOut: boolean }>>({});
	let tries = $state<Record<string, number>>({});
	// An account's sign-in done, wherever it was started: its list is read again.
	let was = '';
	$effect(() => {
		const now = signIn.account;
		if (was && now === '') untrack(() => (tries[was] = (tries[was] ?? 0) + 1));
		was = now;
	});
	// The takeouts whose list of files is being read, each account's one.
	let reading = $state<Record<string, boolean>>({});
	// The accounts, not the overview they come in: that is new every second
	// of a download, and each would read Google's lists again.
	const ids = $derived(accounts.map((a) => a.id).join('\n'));
	$effect(() => {
		for (const a of ids.split('\n').filter(Boolean)) {
			void tries[a];
			untrack(() => read(a));
		}
	});
	function read(a: string) {
		// The list seen last shows at once; Google's answer replaces it.
		lists[a] = seen.get(a) ?? null;
		delete failed[a];
		local[a] = [];
		refused = '';
		getTakeouts(a).then(
			async (l) => {
				seen.set(a, l);
				// Google's answer replaces the rows a menu was opened on.
				if (menu?.account === a) menu = null;
				lists[a] = l;
				// A ready takeout made on Google: read its list of files, one at a
				// time, to say what it holds.
				for (const t of l) {
					if (t.known || t.years?.length || t.status !== 'ready') continue;
					reading[t.id] = true;
					try {
						t.years = (await readContents(a, t.id)).years;
						lists[a] = [...l];
					} catch {
						break; // no download from this account yet: nothing to read with
					} finally {
						delete reading[t.id];
					}
				}
			},
			(e) => {
				failed[a] = { line: e instanceof ApiError && e.status === 424 ? text.noBrowser : text.takeoutsFailed, signedOut: e instanceof ApiError && e.status === 401 };
				getTakeouts(a, true).then((l) => (local[a] = l), () => {});
			}
		);
	}

	// One row of the table: what it is, what it brought, its state and what
	// can be done. The colour is the status's, on the dot and on the button.
	type Act = 'download' | 'resume' | 'retry' | 'timer' | 'more' | '';
	type Row = {
		key: string;
		/** The import it opens; '' while it has placed nothing. */
		open: string;
		icon: IconName;
		name: string;
		from: string;
		at: Date;
		record?: ImportRecord;
		status: string;
		detail: string;
		tone: string;
		act: Act;
		takeout?: Takeout;
		account?: string;
	};

	const rows = $derived.by(() => {
		if (records === null) return null;
		const byId = new Map(records.map((r) => [r.id, r]));
		const out: Row[] = [];
		const told = new Set<string>();
		let settled = true;
		for (const { id: a } of accounts) {
			const list = lists[a] ?? (failed[a] ? local[a] : null);
			if (!list) {
				settled = false;
				continue;
			}
			for (const t of list) {
				const record = byId.get(t.Job);
				told.add(t.Job);
				const live = !failed[a] && t.status !== 'expired';
				out.push({
					key: t.Job,
					open: record?.photos || record?.videos ? t.Job : '',
					icon: iconOf.takeout,
					name: takeoutName(a, t, !!reading[t.id]),
					from: text.importFrom.takeout,
					at: new Date(t.Created),
					record,
					...(live ? rowOf(t, a) : { ...pastOf(t), detail: '', act: '' as const }),
					takeout: t,
					account: a
				});
			}
		}
		for (const r of records) {
			// A takeout waits for its account's list, which names it.
			if (told.has(r.id) || (r.kind === 'takeout' && !r.name && !settled)) continue;
			const now = r.id === running;
			out.push({
				key: r.id,
				open: r.photos || r.videos ? r.id : '',
				icon: iconOf[r.kind],
				name: recordName(r),
				from: text.importFrom[r.kind],
				at: new Date(r.at),
				record: r,
				status: now ? text.statusImporting : r.ended ? text.statusAllHere : text.statusStopped,
				detail: '',
				tone: now ? 'accent' : r.ended ? 'ok' : 'warn',
				act: ''
			});
		}
		return out.sort((x, y) => y.at.getTime() - x.at.getTime());
	});

	// As its last count said, when its download ended.
	const missing = (t: Takeout) => (t.local?.declared ?? 0) - (t.local?.present ?? 0);

	function rowOf(t: Takeout, account: string): Pick<Row, 'status' | 'detail' | 'tone' | 'act'> {
		const job = app.jobs[account];
		const until = t.Expires ? text.until(day(new Date(t.Expires))) : '';
		const l = t.local;
		const all = l && l.of > 0 && l.parts === l.of;
		// While Google still prepares it, it is the preparing row; its parts
		// are counted once they are known.
		if (job?.running && job.stage !== 'waiting' && job.export?.startsWith(t.id))
			return { status: text.statusDownloading, detail: job.of > 0 ? text.partsOf(Math.max(job.parts - 1, 0), part(job).of) : '', tone: 'accent', act: '' };
		if (t.status === 'preparing') return { status: text.statusPreparing, detail: '', tone: 'warn', act: 'timer' };
		if (all && missing(t) > 0) return { status: text.statusMissing(missing(t).toLocaleString('en')), detail: until, tone: 'err', act: 'retry' };
		if (all) return { status: text.statusAllHere, detail: until, tone: 'ok', act: 'more' };
		if (l) return { status: text.paused, detail: text.partsOf(l.parts, l.of), tone: 'accent', act: 'resume' };
		return { status: text.statusReady, detail: until, tone: 'ok', act: 'download' };
	}

	// One no longer on Google, or Google not answering: how it ended here.
	function pastOf(t: Takeout): { status: string; tone: string } {
		const l = t.local;
		// Its library is away: what came is not known.
		if (!l) return { status: app.overview?.gone ? '—' : text.statusNotDownloaded, tone: 'faint' };
		if (!l.declared) return { status: l.of ? text.partsOf(l.parts, l.of) : text.parts(l.parts), tone: 'warn' };
		return missing(t) > 0 ? { status: text.statusMissing(missing(t).toLocaleString('en')), tone: 'warn' } : { status: text.statusAllHere, tone: 'ok' };
	}

	// Why the last download asked for did not start, said above the list.
	let refused = $state('');
	async function bring(o: Parameters<typeof startJob>[0]) {
		refused = '';
		try {
			await startJob(o);
			goto('/bringing');
		} catch (e) {
			refused = startFailure(e);
		}
	}
	const download = (t: Takeout, account: string, again = false) => {
		app.picked[account] = t.id;
		return bring({ account, export: t.id, again });
	};
	// The ⋯ of a row: the same menu as a folder's, at the end of the button.
	// Pressed again, the ⋯ closes it.
	let menu = $state<{ key: string; account: string; anchor: Element; items: MenuItem[] } | null>(null);
	function more(e: MouseEvent, t: Takeout, account: string) {
		if (menu?.key === t.Job) {
			menu = null;
			return;
		}
		const anchor = e.currentTarget as HTMLElement;
		const items: MenuItem[] = [{ icon: 'arrow-clockwise', label: text.downloadAgain, run: () => download(t, account, true) }];
		// Where its photos are: the profile it went in, which a rename of the
		// account's does not move.
		const l = t.local;
		if (l) items.push(...folderItems(async () => (await folderOf({ profile: l.profile || undefined, account })).path));
		menu = { key: t.Job, account, anchor, items };
	}

	// A row opens its import; its button, its ⋯ and its link are their own.
	function opened(e: MouseEvent, r: Row) {
		if (r.open && !(e.target as Element).closest('button, a')) goto(urlOf({ kind: 'import', id: r.open }));
	}

	// ↑ and ↓ go from row to row, as in a list of Finder's; Return opens the
	// one reached, its link.
	let body = $state<HTMLElement>();
	function key(e: KeyboardEvent) {
		if ((e.key !== 'ArrowDown' && e.key !== 'ArrowUp') || !body || e.defaultPrevented || document.querySelector('[role=dialog],[role=menu]')) return;
		const at = e.target as Element;
		if (at !== document.body && !body.contains(at)) return;
		const links = [...body.querySelectorAll<HTMLElement>('a.name')];
		if (links.length === 0) return;
		e.preventDefault();
		const i = links.indexOf(at as HTMLElement);
		const next = i < 0 ? (e.key === 'ArrowDown' ? 0 : links.length - 1) : Math.max(0, Math.min(links.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)));
		links[next].focus();
		links[next].scrollIntoView({ block: 'nearest' });
	}

	// How long Google has been preparing, counted while the page is open.
	let now = $state(Date.now());
	onMount(() => {
		const t = setInterval(() => {
			now = Date.now();
			// One stopped may have placed nothing: no change says it.
			if (running) readRunning();
		}, 1000);
		return () => {
			clearInterval(t);
			clearTimeout(later);
		};
	});
	function since(iso: string) {
		const s = Math.max(0, Math.floor((now - new Date(iso).getTime()) / 1000));
		const p = (n: number) => String(n).padStart(2, '0');
		return `${Math.floor(s / 3600)}:${p(Math.floor(s / 60) % 60)}:${p(s % 60)}`;
	}
	const count = (n: number | undefined) => (n === undefined ? '—' : n.toLocaleString('en'));
</script>

<svelte:window onkeydown={key} />

<div class="listing">
	<header>
		<h1>{text.imports}</h1>
	</header>

	{#each accounts.filter((a) => failed[a.id]) as a (a.id)}
		{@const f = failed[a.id]}
		{@const again = signingInAgain(() => a.id)}
		<!-- What went wrong is the engine's to log; the person is told what
		     they can do. -->
		<div class="trouble {f.signedOut ? 'warn' : 'accent'}" in:reveal out:reveal={{ leaving: true }}>
			{#if f.signedOut}
				<p>{again.here ? text.signingIn : text.bannerSignedOut(a.email)}</p>
				<button class="pill" disabled={again.busy} onclick={() => signInAgain(a.id)}>{text.signInAgain}</button>
			{:else}
				<p>{a.email} · {f.line}</p>
				<button class="pill" onclick={() => (tries[a.id] = (tries[a.id] ?? 0) + 1)}>{text.retry}</button>
			{/if}
		</div>
	{/each}

	{#if rows === null || (rows.length === 0 && accounts.some((a) => lists[a.id] === null && !failed[a.id]))}
		<Skeleton label={text.readingImports} />
	{:else if rows.length === 0}
		<p class="muted">{text.noImports}</p>
	{:else}
		{#if refused}<p class="refused">{refused}</p>{/if}
		<div class="squeeze" in:reveal out:reveal={{ leaving: true }}>
			<table>
				<thead>
					<tr><th>{text.importCol}</th><th>{text.fromCol}</th><th>{text.dateCol}</th><th class="n">{text.photosCol}</th><th class="n">{text.videosCol}</th><th>{text.statusCol}</th><th></th></tr>
				</thead>
				<tbody bind:this={body}>
					{#each rows as r (r.key)}
						<tr in:swap animate:flip={moving()} class:opens={!!r.open} onclick={(e) => opened(e, r)}>
							<td>
								{#if r.open}
									<a class="name" href={urlOf({ kind: 'import', id: r.open })}><Icon name={r.icon} size={16} /><b>{r.name}</b></a>
								{:else}
									<span class="name"><Icon name={r.icon} size={16} /><b>{r.name}</b></span>
								{/if}
							</td>
							<td>{r.from}</td>
							<td>{day(r.at)}<span class="sep">{', '}</span><span class="then">{clock(r.at)}</span></td>
							<td class="n">{count(r.record?.photos)}</td>
							<td class="n">{count(r.record?.videos)}</td>
							<td>
								<span class="status {r.tone}"><i></i><span><b>{r.status}</b>{#if r.detail}<small>{r.detail}</small>{/if}</span></span>
							</td>
							<td class="act {r.tone}">
								{#if r.takeout && r.account}
									{@const t = r.takeout}
									{@const a = r.account}
									{#if r.act === 'download'}<button class="pill" onclick={() => download(t, a)}>{text.download}</button>
									{:else if r.act === 'resume'}<button class="pill" onclick={() => download(t, a)}>{text.resume}</button>
									{:else if r.act === 'retry'}<button class="pill" onclick={() => download(t, a, true)}>{text.retry}</button>
									{:else if r.act === 'timer'}<span class="slot timer"><Icon name="stopwatch" size={14} />{since(t.Created)}</span>
									{:else if r.act === 'more'}
										<span class="slot"
											><button class="more" aria-haspopup="menu" aria-label={text.moreActions} onclick={(e) => more(e, t, a)}><Icon name="three-dots" size={16} /></button></span
										>
									{/if}
								{/if}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</div>

{#if menu}<Menu items={menu.items} anchor={menu.anchor} onclose={() => (menu = null)} />{/if}

<style>
	th.n,
	th:nth-child(7) {
		width: var(--size-slot-w);
	}
	.n {
		text-align: right;
		font-variant-numeric: tabular-nums;
	}
	a.name {
		color: inherit;
		text-decoration: none;
	}
	tr.opens {
		cursor: pointer;
	}
	tbody td {
		transition: background-color var(--motion-fast) var(--ease-out);
	}
	tr.opens:hover td,
	tr:has(a.name:focus-visible) td {
		background: var(--state-hover);
	}
	a.name:focus-visible {
		outline: none;
	}
	/* Too narrow for seven columns on one line: the time goes under the day. */
	.sep {
		white-space: pre;
	}
	@container style(--squeezed: 1) {
		.sep {
			display: none;
		}
		.then {
			display: block;
			font-size: var(--text-subheadline);
			color: var(--faint);
		}
	}
	.refused {
		color: var(--err);
	}
	.trouble .pill {
		width: auto;
		padding: 0 var(--space-16);
	}
	.trouble {
		display: flex;
		align-items: center;
		gap: var(--space-16);
		color: var(--muted);
	}
</style>
