#!/bin/sh
# homewend — Copyright (C) 2026 ruvido
# SPDX-License-Identifier: AGPL-3.0-or-later

# Builds homewend-raw, linked with LibRaw, into electron/engine
# beside the engine, where electron-builder takes it into the app. LibRaw's
# own licence goes with it (LGPL-2.1, NOTICE).
#
# Usage: tools/libraw/build.sh
# The tarball is downloaded into $TMPDIR/homewend-libraw unless it is already
# there, and checked against its sha256 either way.
set -eu

version=0.21.5
url="https://www.libraw.org/data/LibRaw-$version.tar.gz"
sha256=a74a2e68303d3b9219f82318f935b28c5c4abd7f2c9f7dbf8faa4997c9038305

here="$(cd "$(dirname "$0")" && pwd)"
out="$here/../../electron/engine"
work="${TMPDIR:-/tmp}/homewend-libraw"
tarball="$work/LibRaw-$version.tar.gz"

mkdir -p "$work" "$out"
[ -f "$tarball" ] || curl -fsSL -o "$tarball" "$url"
# sha256sum where there is one, shasum on macOS.
if command -v sha256sum >/dev/null; then sum=sha256sum; else sum="shasum -a 256"; fi
echo "$sha256  $tarball" | $sum -c -
rm -rf "$work/LibRaw-$version"
tar -xzf "$tarball" -C "$work"
src="$work/LibRaw-$version"
jobs="$(nproc 2>/dev/null || sysctl -n hw.ncpu)"
make=make
command -v make >/dev/null || make=mingw32-make

# Each system its own way. macOS: both Apple silicon and Intel in one file,
# its C++ runtime the system's; no OpenMP with Apple's compiler. Windows:
# MinGW, everything inside the .exe, the Windows API for wide paths and,
# for LibRaw's byte order, Winsock.
# Elsewhere: OpenMP spreads the demosaic over the cores, when the compiler
# has its static library (Void: libgomp-devel).
omp=
gomp=
arch=
static="-static-libstdc++ -static-libgcc"
exe=homewend-raw
libs=
case "$(uname -s)" in
Darwin)
	# The oldest macOS Electron runs on: else the helper asks for the build machine's.
	arch="-arch arm64 -arch x86_64 -mmacosx-version-min=12.0"
	static=
	;;
MINGW* | MSYS*)
	static=-static
	# Its open_file takes wide names: library and helper must agree on it.
	arch="-DLIBRAW_WIN32_UNICODEPATHS"
	exe=homewend-raw.exe
	libs="-lshell32 -lws2_32"
	;;
*)
	# Nothing asked of the system, its C library included: built on a newer
	# one, the helper did not start on Ubuntu 22.04 (glibc 2.35).
	static=-static
	gomp="$(g++ -print-file-name=libgomp.a)"
	if [ -f "$gomp" ] && echo '#include <omp.h>' | g++ -fopenmp -E -x c++ - >/dev/null 2>&1; then
		omp=-fopenmp
	else
		gomp=
	fi
	;;
esac
echo "OpenMP: ${omp:-no}"

# shortcut: no zlib, JPEG or Jasper, so deflate (floating-point) DNG, lossy
# DNG and RED files are not read; add them when someone has such files.
flags="-O3 -I. -w $omp $arch"
$make -C "$src" -f Makefile.dist -j"$jobs" lib/libraw.a CFLAGS="$flags" LDADD=
# LibRaw inside, with its source shipped so it can be relinked, as the LGPL
# asks (NOTICE); the C++ runtime inside too; the C library the system's on
# macOS, inside elsewhere.
g++ -DLIBRAW_NOTHREADS -O3 -w $arch -I"$src" $static -o "$out/$exe" \
	"$here/homewend-raw.cpp" "$src/lib/libraw.a" $gomp ${gomp:+-lpthread} -lm $libs
strip "$out/$exe" 2>/dev/null || true
cp "$src/LICENSE.LGPL" "$out/LibRaw.LICENSE.LGPL"
cp "$src/COPYRIGHT" "$out/LibRaw.COPYRIGHT"
# LibRaw's source, as built, goes with the release (NOTICE).
cp "$tarball" "$out/"
