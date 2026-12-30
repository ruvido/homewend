#!/bin/sh
# homewend — Copyright (C) 2026 ruvido
# SPDX-License-Identifier: AGPL-3.0-or-later

# Installs the latest homewend release for this machine, the desktop app and
# the command line together:
#
#   curl -fsSL https://homewend.app/install.sh | sh
#
# The command line alone, as on a server:
#
#   curl -fsSL https://homewend.app/install.sh | sh -s -- --cli
#
# Where there is no desktop app yet (a Mac, Linux on arm64) it is the command
# line alone too. Both go to ~/.local/bin, or to HOMEWEND_INSTALL_DIR if set.
# Nothing needs root, and what is downloaded is checked against the release's
# checksums before any of it is installed.
set -eu

repo="ruvido/homewend"
dir="${HOMEWEND_INSTALL_DIR:-$HOME/.local/bin}"

fail() {
	echo "homewend: $*" >&2
	exit 1
}

app=yes
for arg in "$@"; do
	case "$arg" in
	--cli) app="" ;;
	*) fail "unknown option $arg: only --cli, for the command line alone" ;;
	esac
done

case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail "no build for $(uname -s) yet: Mac and Linux only" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "no build for $(uname -m) yet: amd64 and arm64 only" ;;
esac

if command -v sha256sum >/dev/null 2>&1; then
	sha256() { sha256sum "$1" | cut -d' ' -f1; }
else
	sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
fi

binary="homewend_${os}_${arch}"
appimage="Homewend-linux-x86_64.AppImage"
[ "$os/$arch" = linux/amd64 ] || app=""
url="https://github.com/$repo/releases/latest/download"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# The script itself arrives on stdin, so stderr is what says whether this is
# a terminal and how wide it is. Everything below is drawn and wrapped to that
# width: a line longer than the window wraps wherever the terminal likes.
cols=0
if [ -t 2 ]; then
	cols="$(stty size <&2 2>/dev/null | cut -d' ' -f2)"
fi
[ "${cols:-0}" -gt 0 ] || cols=80

# homewend.app's blue, and a dark slate for the part of the bar still to
# come: the terminal's own dim is a light grey that competes with the blue.
blue="$(printf '\033[38;2;122;162;247m')" dim="$(printf '\033[38;2;59;66;97m')" off="$(printf '\033[0m')"
case "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in
*[Uu][Tt][Ff]-8* | *[Uu][Tt][Ff]8*) cell_done="━" cell_left="━" ;;
*) cell_done="#" cell_left="-" ;;
esac

mb() {
	echo "$(($1 / 1048576)).$(($1 % 1048576 * 10 / 1048576))"
}

# One line of progress. curl's own bar cannot be styled, so this one is drawn
# from the size in the response headers and the size of the file so far.
bar() { # file
	total=0 have=0
	if [ -f "$tmp/headers" ]; then
		# The redirects on the way announce a length of 0; the last one counts.
		total="$(tr -d '\r' <"$tmp/headers" | awk 'tolower($1) == "content-length:" { n = $2 } END { print n + 0 }')"
	fi
	if [ -f "$1" ]; then
		have="$(($(wc -c <"$1")))"
	fi
	cells=$((cols > 64 ? 40 : cols - 24))
	# No "total > 0 ? have / total : 0": macOS's sh is bash 3.2, which divides
	# in the branch it does not take, and a length of 0 stops the script.
	fill=0 pct=0
	if [ "$total" -gt 0 ]; then
		fill=$((have * cells / total))
		pct=$((have * 100 / total))
	fi
	full="" rest="" i=0
	while [ "$i" -lt "$cells" ]; do
		if [ "$i" -lt "$fill" ]; then full="$full$cell_done"; else rest="$rest$cell_left"; fi
		i=$((i + 1))
	done
	printf '\r%s%s%s%s%s %3d%%  %s / %s MB\033[K' "$blue" "$full" "$dim" "$rest" "$off" \
		"$pct" "$(mb "$have")" "$(mb "$total")" >&2
}

# The file of the release named $1, at $2, checked.
fetch() {
	echo "downloading $1"
	rm -f "$tmp/headers"
	curl -fsSL -D "$tmp/headers" "$url/$1" -o "$2" 2>"$tmp/error" &
	download=$!
	if [ -t 2 ]; then
		while kill -0 "$download" 2>/dev/null; do
			bar "$2"
			sleep 0.1
		done
		bar "$2"
		echo >&2
	fi
	wait "$download" || {
		cat "$tmp/error" >&2
		fail "download failed: $url/$1"
	}
	want="$(grep " $1\$" "$tmp/checksums.txt" | cut -d' ' -f1)"
	[ -n "$want" ] || fail "$1 is not in the release's checksums"
	[ "$(sha256 "$2")" = "$want" ] || fail "checksum mismatch: the download is damaged, nothing was installed"
	chmod 755 "$2"
}

curl -fsSL "$url/homewend_checksums.txt" -o "$tmp/checksums.txt" || fail "download failed: $url/homewend_checksums.txt"
fetch "$binary" "$tmp/homewend"
[ -z "$app" ] || fetch "$appimage" "$tmp/homewend-desktop"

mkdir -p "$dir"
mv "$tmp/homewend" "$dir/homewend"
if [ -n "$app" ]; then
	mv "$tmp/homewend-desktop" "$dir/homewend-desktop"
	# In the application menu from now: opened, the app writes the same entry
	# again as it wants it (electron/main.js, desktopEntry).
	data="${XDG_DATA_HOME:-$HOME/.local/share}"
	icons="$data/icons/hicolor/512x512/apps"
	mkdir -p "$data/applications" "$icons"
	cat >"$data/applications/homewend-desktop.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=Homewend
Comment=Your photo library, on your own disk
Exec="$dir/homewend-desktop" %U
Icon=homewend-desktop
Terminal=false
StartupWMClass=homewend-desktop
Categories=Graphics;
EOF
	if [ ! -f "$icons/homewend-desktop.png" ]; then
		(cd "$tmp" && "$dir/homewend-desktop" --appimage-extract 'usr/share/icons/hicolor/*/apps/*.png' >/dev/null 2>&1) || true
		# The largest it carries.
		icon="$(find "$tmp/squashfs-root" -name '*.png' -type f -exec ls -S {} + 2>/dev/null | head -n 1)"
		[ -z "$icon" ] || cp "$icon" "$icons/homewend-desktop.png"
	fi
fi
# What to do next, in full: whoever piped this into sh has nothing else to
# read yet.
case ":$PATH:" in
*":$dir:"*) run=homewend open=homewend-desktop ;;
*) run="$dir/homewend" open="$dir/homewend-desktop" ;;
esac
# The commands to type in homewend.app's blue, when this is a terminal.
if [ -t 1 ]; then
	on="$blue"
else
	on="" off=""
fi
# Prose breaks between words, at the width of the window.
say() {
	echo "$*" | fold -s -w "$((cols > 80 ? 80 : cols))"
}
echo
version="$("$dir/homewend" version)"
if [ -n "$app" ]; then
	say "Homewend $version is installed: the desktop app and the command line."
	echo
	say "Open Homewend from your application menu, or type:"
	echo
	echo "  ${on}$open${off}"
	echo
else
	say "homewend $version is installed in $dir."
	echo
	say "Next, sign in to Google, once. A small window opens; your password goes to Google only:"
	echo
	echo "  ${on}$run login${off}"
	echo
	say "Then bring your photos home, here one year of them:"
	echo
	echo "  ${on}$run takeout 2025${off}"
	echo
	say "To send this computer's photos to a library on another one:"
	echo
	echo "  ${on}$run help pair${off}"
	echo
fi
echo "All the commands: ${on}$run help${off}"
case ":$PATH:" in
*":$dir:"*) ;;
*) say "($dir is not in your PATH: add it to type just \"homewend\".)" ;;
esac
