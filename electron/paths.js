// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Photos copied from the page: the engine's urls it gives, turned into one
// ask for where they are on disk. Apart from main.js so it can be tested
// without Electron.

/** The engine's cookie: Node's fetch has none of the window's, so the
 *  engine's token, from its address, goes as the cookie it sets for the page. */
const cookieOf = (engine) => ({ Cookie: 'homewend=' + new URL(engine).searchParams.get('t') });

/** The one ask for where files (the engine's /api/path/ urls) are, or null
 *  when one of them, or the picture (an /api/preview/ url), is not the
 *  engine's. */
function pathsAsk(engine, files, picture) {
	const ours = (u, route) =>
		typeof u === 'string' && URL.canParse(u) && new URL(u).origin === new URL(engine).origin && new URL(u).pathname.startsWith(route);
	if (!Array.isArray(files) || !files.every((f) => ours(f, '/api/path/')) || (picture && !ours(picture, '/api/preview/'))) return null;
	// Asked in one request: a whole library selected is one ask, not one
	// per photo.
	const keys = files.map((f) => {
		const u = new URL(f);
		return { hash: decodeURIComponent(u.pathname.slice('/api/path/'.length)), profile: u.searchParams.get('profile') ?? '' };
	});
	return {
		url: new URL('/api/paths', engine),
		init: { method: 'POST', headers: { 'Content-Type': 'application/json', ...cookieOf(engine) }, body: JSON.stringify(keys) }
	};
}

/** The paths in the engine's answer, one per file asked ("" for one not
 *  held); undefined when the answer is not that. */
function pathsIn(answer) {
	const paths = answer?.paths;
	return Array.isArray(paths) ? paths : undefined;
}

module.exports = { cookieOf, pathsAsk, pathsIn };
