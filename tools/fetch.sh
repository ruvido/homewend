# homewend — Copyright (C) 2026 ruvido
# SPDX-License-Identifier: AGPL-3.0-or-later

# Read by the build.sh of each helper (. "$here/../fetch.sh"): where they
# build, where their programs go, and how a source is had.

out="$here/../../electron/engine"
work="${TMPDIR:-/tmp}/homewend-$(basename "$here")"
mkdir -p "$work" "$out"
jobs="$(nproc 2>/dev/null || sysctl -n hw.ncpu)"

# fetch URL SHA256 unpacks the tarball at URL afresh into $work. It is
# downloaded there unless it is already, and checked either way; it goes
# beside the programs too, to be released with the app that carries them
# (NOTICE).
fetch() {
	tarball="$work/${1##*/}"
	[ -f "$tarball" ] || curl -fsSL -o "$tarball" "$1"
	# sha256sum where there is one, shasum on macOS.
	if command -v sha256sum >/dev/null; then sum=sha256sum; else sum="shasum -a 256"; fi
	echo "$2  $tarball" | $sum -c -
	src="${tarball%.tar.*}"
	rm -rf "$src"
	tar -xf "$tarball" -C "$work"
	cp "$tarball" "$out/"
}
