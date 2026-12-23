#!/bin/sh
# homewend — Copyright (C) 2026 ruvido
# SPDX-License-Identifier: AGPL-3.0-or-later

# Builds the ffmpeg the Linux app carries into electron/engine: LGPL alone,
# and no more of it than internal/thumb asks, a video's first frame and the
# tiles of a HEIC. Nothing asked of the system, its C library included.
# dav1d is in it for AV1, which FFmpeg decodes only on a graphics card.
#
# Usage: tools/ffmpeg/build.sh
# Needs nasm, meson, ninja and pkg-config.
set -eu

here="$(cd "$(dirname "$0")" && pwd)"
. "$here/../fetch.sh"

fetch https://downloads.videolan.org/pub/videolan/dav1d/1.5.5/dav1d-1.5.5.tar.xz \
	ca96b1d0ba3f01f55de7231d775892b64994ba061aaeeaaa4f662a390b3abf9e
dav1d="$work/dav1d"
rm -rf "$dav1d"
meson setup "$src/build" "$src" --prefix="$dav1d" --libdir=lib --buildtype=release \
	--default-library=static -Denable_tools=false -Denable_tests=false
ninja -C "$src/build" -j"$jobs" install
cp "$src/COPYING" "$out/dav1d.COPYING"

# Its signature was checked when it was pinned, with the key of ffmpeg.org,
# FCF9 86EA 15E6 E293 A564 4F10 B432 2F04 D676 58D8.
fetch https://ffmpeg.org/releases/ffmpeg-8.1.4.tar.xz \
	8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac
cd "$src"

# What phones and cameras record, in the files the library takes for videos
# (videoTypes), and Photoshop's pictures. ffmpeg itself selects the filters
# that turn a frame upright.
demuxers=mov,matroska,avi,dv,mpegts,mpegps,hevc,image2,image_psd_pipe
decoders=h264,hevc,libdav1d,vp8,vp9,mpeg4,h263,msmpeg4v2,msmpeg4v3,mpeg1video,mpeg2video,vc1,mjpeg,prores,prores_raw,apv,dnxhd,cfhd,dvvideo,psd
parsers=h264,hevc,av1,vp8,vp9,mpeg4video,h263,mpegvideo,vc1,mjpeg,apv,dnxhd,aac,ac3,mpegaudio
set -- --disable-everything --disable-autodetect --disable-network --disable-doc --disable-debug \
	--disable-programs --enable-ffmpeg --enable-libdav1d \
	--enable-protocol=file,pipe --enable-demuxer="$demuxers" --enable-decoder="$decoders" --enable-parser="$parsers" \
	--enable-bsf=extract_extradata --enable-filter=scale \
	--enable-encoder=mjpeg,wrapped_avframe --enable-muxer=image2pipe,yuv4mpegpipe
PKG_CONFIG_PATH="$dav1d/lib/pkgconfig" ./configure "$@" --pkg-config-flags=--static --extra-ldflags=-static
make -j"$jobs" ffmpeg
strip -o "$out/ffmpeg" ffmpeg
cp COPYING.LGPLv2.1 "$out/ffmpeg.COPYING.LGPLv2.1"
