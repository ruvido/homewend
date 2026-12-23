// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Builds the engine, then the app around it, both with the version from
// version.js. Here and not in package.json's scripts: npm runs those with
// cmd.exe on Windows, which has no $(...) to put the version in.
// Nothing is published from here: the release workflow uploads what it needs.
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const builder = require('electron-builder');
const version = require('./version.js');

const engine = path.join(__dirname, 'engine');
const go = (env, out) =>
	execFileSync('go', ['build', '-trimpath', '-ldflags', `-X main.version=${version}`, '-o', out, './cmd/homewend'], {
		cwd: path.join(__dirname, '..'),
		stdio: 'inherit',
		env: { ...process.env, ...env },
	});
if (process.platform === 'darwin') {
	// One engine for Apple silicon and Intel, as the raw helper is: both
	// Macs' apps take the same file.
	const arm = path.join(engine, 'homewend-arm64');
	const intel = path.join(engine, 'homewend-amd64');
	go({ GOARCH: 'arm64' }, arm);
	go({ GOARCH: 'amd64' }, intel);
	execFileSync('lipo', ['-create', '-output', path.join(engine, 'homewend'), arm, intel], { stdio: 'inherit' });
} else {
	// The trailing separator makes -o a folder: go build names the binary,
	// homewend or homewend.exe. Without cgo, as the CLI is released: it asks
	// no version of the system's C library.
	go({ CGO_ENABLED: '0' }, engine + path.sep);
}
builder.build({ config: { extraMetadata: { version } }, publish: 'never' }).catch((err) => {
	console.error(err);
	process.exit(1);
});
