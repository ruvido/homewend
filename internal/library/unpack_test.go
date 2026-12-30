// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

// A copy cut short leaves a name that is not the part: it must be written
// again whole, not taken for a finished link.
func TestABareVideoReplacesWhatAnInterruptedCopyLeft(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	part := filepath.Join(dir, "IMG_0010-025.mov")
	if err := os.WriteFile(part, []byte("the whole video"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	target := filepath.Join(out, "Takeout", "Google Photos", "IMG_0010-025.mov")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("the who"), 0o644); err != nil {
		t.Fatal(err)
	}

	if n, err := UnpackPart(context.Background(), part, out, ""); err != nil || n != 1 {
		t.Fatalf("got %d, %v", n, err)
	}
	if got, _ := os.ReadFile(target); string(got) != "the whole video" {
		t.Errorf("got %q", got)
	}
}

// A part whose bytes changed on the way fails its CRC-32 on unpacking, and
// says it is damaged, so it can be downloaded again rather than trusted.
func TestADamagedPartSaysSo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	part := filepath.Join(dir, "takeout-001.zip")
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	// Stored, not deflated, so the photo's bytes sit in the file as they are.
	f, err := w.CreateHeader(&zip.FileHeader{Name: "Takeout/Google Photos/IMG_1.jpg", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("the photo, every byte of it"))
	w.Close()
	if err := os.WriteFile(part, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, err := UnpackPart(context.Background(), part, filepath.Join(dir, "good"), ""); err != nil || n != 1 {
		t.Fatalf("intact part: %d files, %v", n, err)
	}

	data := bytes.Replace(buf.Bytes(), []byte("every"), []byte("EVERY"), 1)
	if err := os.WriteFile(part, data, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := UnpackPart(context.Background(), part, filepath.Join(dir, "out"), ""); !errors.Is(err, ErrDamaged) {
		t.Errorf("got %v, want ErrDamaged", err)
	}
	if err := os.WriteFile(part, []byte("not a zip at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := UnpackPart(context.Background(), part, filepath.Join(dir, "out"), ""); !errors.Is(err, ErrDamaged) {
		t.Errorf("not a zip: got %v, want ErrDamaged", err)
	}
}

// What is on the disk is checked against what was written to it.
func TestAFileIsReadBackAgainstItsChecksum(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "IMG_1.jpg")
	data := []byte("the photo, every byte of it")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := readsBack(path, crc32.ChecksumIEEE(data)); err != nil {
		t.Errorf("intact file: %v", err)
	}
	if err := readsBack(path, crc32.ChecksumIEEE([]byte("another photo"))); !errors.Is(err, ErrNotWritten) {
		t.Errorf("changed file: got %v, want ErrNotWritten", err)
	}
}

// A zip's entries land under the destination at their own path, with nothing
// added in front: the root of the archive is the destination.
func TestAZipUnpacksAtItsOwnPaths(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	part := filepath.Join(dir, "takeout-001.zip")
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create("Takeout/Google Photos/Album/IMG_0001.jpg")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("jpeg"))
	w.Close()
	if err := os.WriteFile(part, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if n, err := UnpackPart(context.Background(), part, out, ""); err != nil || n != 1 {
		t.Fatalf("UnpackPart: %d, %v", n, err)
	}
	want := filepath.Join(out, "Takeout", "Google Photos", "Album", "IMG_0001.jpg")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("%s not written: %v", want, err)
	}
}

// A stop is heard between two files of a zip, not after the last.
func TestAStoppedUnpackWritesNothingMore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	part := filepath.Join(dir, "takeout-001.zip")
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"Takeout/Google Photos/A.jpg", "Takeout/Google Photos/B.jpg"} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(name))
	}
	w.Close()
	if err := os.WriteFile(part, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if n, err := UnpackPart(ctx, part, filepath.Join(dir, "out"), ""); !errors.Is(err, context.Canceled) || n != 0 {
		t.Errorf("stopped: %d files, %v", n, err)
	}
}

// In a takeout made by hand, Photos' folder is the one whose photos have
// their sidecars, whatever its name and wherever a sidecar travels; only it
// is unpacked and counted, and other products never touch the disk.
func TestOnlyPhotosFolderOfATakeoutComesOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name string, files map[string]string) string {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		for entry, data := range files {
			f, err := w.Create(entry)
			if err != nil {
				t.Fatal(err)
			}
			f.Write([]byte(data))
		}
		w.Close()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	first := write("takeout-001.ZIP", map[string]string{
		"Takeout/Google Foto/Foto dal 2024/A.jpg":                            "photo",
		"Takeout/Google Foto/Foto dal 2024/A.jpg.supplemental-metadata.json": "{}",
		"Takeout/Google Foto/Foto dal 2024/B.jpg":                            "photo",
		"Takeout/Drive/holiday.jpg":                                          "a picture in Drive",
		"Takeout/Drive/report.pdf":                                           "a long document",
	})
	second := write("takeout-002.zip", map[string]string{
		"Takeout/Google Foto/Foto dal 2024/B.jpg.supplemental-metadata.json": "{}",
		"Takeout/YouTube/video.mp4": "a video",
	})
	folder, err := PhotosFolder([]string{first, second})
	if err != nil || folder != "Takeout/Google Foto/" {
		t.Fatalf("folder %q, %v", folder, err)
	}
	if n, err := UnpackedBytes(first, folder); err != nil || n != int64(len("photo")*2+len("{}")) {
		t.Errorf("room: %d, %v", n, err)
	}
	out := filepath.Join(dir, "out")
	if n, err := UnpackPart(context.Background(), first, out, folder); err != nil || n != 3 {
		t.Fatalf("unpacked %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(out, "Takeout", "Drive")); !os.IsNotExist(err) {
		t.Errorf("Drive came out: %v", err)
	}
	video := write("IMG_0010.mov", nil)
	if n, err := UnpackedBytes(video, folder); err != nil || n != int64(len(mustRead(t, video))) {
		t.Errorf("bare video: %d, %v", n, err)
	}
	if !IsPart(first) || !IsPart(video) || IsPart(filepath.Join(dir, "report.pdf")) {
		t.Error("parts told wrong")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPhotosFolderFindsSidecarsCutShort(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, entry := range []string{
		"Takeout/Google Photos/Photos from 2023/PXL_20230101_123456789.jpg",
		"Takeout/Google Photos/Photos from 2023/PXL_20230101_123456789.jpg.supplemental-metad.json",
	} {
		f, err := w.Create(entry)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte("x"))
	}
	w.Close()
	path := filepath.Join(t.TempDir(), "takeout-001.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if folder, err := PhotosFolder([]string{path}); err != nil || folder != "Takeout/Google Photos/" {
		t.Errorf("folder %q, %v: want Photos' folder found by a Pixel's cut sidecar", folder, err)
	}
}
