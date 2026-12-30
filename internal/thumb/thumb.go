// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package thumb makes the small pictures the window's grid shows, and keeps
// them. Everything is Go but video: no cgo, so the app still cross-compiles.
//
// JPEG is decoded by gen2brain/jpegn, PNG and GIF by the standard library,
// WebP by gen2brain/webp (libwebp turned into Go) and TIFF and BMP by x/image,
// each known by its content, not its name; HEIC by
// gen2brain/heic (a Rust decoder run as WASM, or the system's libheif when
// there is one). The window's pictures are written as JPEG by the standard
// library, a phone's as WebP by gen2brain/webp. A video's first frame is
// ffmpeg's, as every photo app we looked at does it: Ente, Immich,
// PhotoPrism, Photoview.
// When it is there, the tiles of a HEIC are too, for the large picture.
package thumb

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gen2brain/heic"
	"github.com/gen2brain/jpegn"
	"github.com/gen2brain/webp"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"

	"github.com/ruvido/homewend/internal/atomicfile"
	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/raw"
)

// Size is the long edge of a thumbnail: the grid's tiles are about 104 to 180
// pixels, twice that on a high-density screen.
const Size = 256

// PreviewSize is the long edge of the picture the viewer shows a photo with:
// a 1440-pixel-high window at twice the density, so the original is read only
// to zoom in.
const PreviewSize = 2560

// ScreenSize is the long edge of the copy a phone keeps of each photo, for a
// phone that does not say its screen's short edge (ScreenLong).
const ScreenSize = 1080

// ScreenLong is the long edge of the copy of src a phone whose screen's short
// edge is short keeps: the photo's short side as long as the screen's, so a
// portrait fills the width upright and a landscape the height turned, at most
// PreviewSize, which a panorama shown whole along a phone's long side (some
// 2.2 times its short one) does not reach. A file whose size is not read
// here (a video, a raw file not developed) is taken as 16:9: 4:3 and 3:2 get
// more.
func ScreenLong(src string, short int) int {
	w, h := Dimensions(src)
	if w == 0 || h == 0 {
		w, h = 16, 9
	}
	long, side := max(w, h), min(w, h)
	// Rounded up: fitted, the short side is short, not one pixel less.
	return min(PreviewSize, (short*long+side-1)/side)
}

// quality of the JPEG written; the size where artefacts stop showing at Size.
const quality = 80

// webpQuality and webpMethod are those of a WebP written, for a phone that
// may be far away: bytes first. Against a JPEG at quality, on 59 photos of a
// real library (10/12), a screen copy is 24% smaller, its median SSIM 0.949
// against 0.958 (80 matches it, 9% smaller), a thumbnail 12% smaller and its
// SSIM higher. Method 0 writes a screen copy in 290 ms where JPEG takes 70:
// method 2, some 8% smaller, takes twice that, by the thousand copies.
const (
	webpQuality = 75
	webpMethod  = 0
)

// ErrNoDecoder is a file no decoder here reads: a video without ffmpeg, a
// format nobody knows.
var ErrNoDecoder = errors.New("no decoder for this file")

// WebP begins the name of a cache folder whose pictures Make writes as WebP,
// not JPEG: a phone's copies, which go over the air (docs/library.md).
const WebP = "webp-"

// ext is that of the pictures kept in cacheDir.
func ext(cacheDir string) string {
	if strings.HasPrefix(filepath.Base(cacheDir), WebP) {
		return ".webp"
	}
	return ".jpg"
}

// Path is where the thumbnail of the photo with this hash is kept: by
// content, so it never goes stale and a moved photo keeps it. One of an edit
// is under Edited.
func Path(cacheDir, hash string) string {
	if len(hash) < 2 {
		return filepath.Join(cacheDir, hash+ext(cacheDir))
	}
	return filepath.Join(cacheDir, hash[:2], hash+ext(cacheDir))
}

// editMark is between a name and its edit's: no file's version has it, all
// hexadecimal.
const editMark = "-edit-"

// Edited is the name Path keeps the picture of the content or file name by,
// with the edit named digest.
func Edited(name, digest string) string {
	if digest == "" {
		return name
	}
	return name + editMark + digest
}

// ForgetEdits deletes the pictures of hash, with an edit, in cacheDir that are
// of none of digests.
func ForgetEdits(cacheDir, hash string, digests []string) {
	files, _ := filepath.Glob(Path(cacheDir, hash+"*"+editMark+"*"))
	for _, file := range files {
		_, digest, _ := strings.Cut(strings.TrimSuffix(filepath.Base(file), ext(cacheDir)), editMark)
		if !slices.Contains(digests, digest) {
			os.Remove(file)
		}
	}
}

// Make writes the picture of src at dst, with its edit, its long edge size at
// most (Size, PreviewSize, a screen copy's ScreenLong), whole or not at all;
// and at small, with no edit and Size at most, from the same decode: a
// phone's small copies, which would cost a second decode of the photo.
func Make(ctx context.Context, src, dst string, size int, e edit.Edit, small ...string) (err error) {
	// A damaged file a decoder does not survive is a file with no picture,
	// not the end of the program that met it.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("decoding %s: %v", src, r)
		}
	}()
	// What is drawn from: for an edit, what leaves enough in its frame.
	from := size
	if !e.None() {
		from = drawnFrom(src, size, e)
	}
	img, err := picture(ctx, src, from)
	if err != nil {
		return err
	}
	drawn := img
	if !e.None() {
		drawn = fit(rgba(edit.Draw(img, e)), size)
	}
	if err := save(dst, drawn, quality, false); err != nil {
		return err
	}
	for _, s := range small {
		// Not made, it is made when asked.
		save(s, fit(img, Size), quality, false)
	}
	return nil
}

// picture is src as it is shown with no edit, its long edge size at most:
// upright, in sRGB.
func picture(ctx context.Context, src string, size int) (image.Image, error) {
	img, colours, err := decode(ctx, src, size)
	if err != nil {
		return nil, err
	}
	if img.Bounds().Empty() {
		return nil, fmt.Errorf("%w: %s is empty", ErrNoDecoder, src)
	}
	// Scaled first: there are fewer pixels to convert.
	return upright(colours.toSRGB(fit(img, size)), library.Orientation(src)), nil
}

// The import holds an app's edits against its previews (library.Picture).
func init() {
	library.Picture = func(ctx context.Context, src string, size int) (img image.Image, err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("decoding %s: %v", src, r)
			}
		}()
		return picture(ctx, src, size)
	}
}

// save writes img at dst as a JPEG of quality q, or a WebP where Path keeps
// those, whole or not at all; durable also syncs it, for a picture costly to
// make again.
//
// One not durable that is there already stays: it is the same picture, made
// meanwhile for another who asked. On Windows a file being replaced is, for a
// moment, not there for who opens it.
func save(dst string, img image.Image, q int, durable bool) error {
	var buf bytes.Buffer
	var err error
	if filepath.Ext(dst) == ".webp" {
		err = webp.Encode(&buf, img, webp.Options{Quality: webpQuality, Method: webpMethod})
	} else {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: q})
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if !durable {
		placing.Lock()
		defer placing.Unlock()
		if _, err := os.Stat(dst); err == nil {
			return nil
		}
	}
	// Two programs may make the same one: each writes its own file.
	err = atomicfile.Write(dst, buf.Bytes(), 0o600, durable)
	if err != nil {
		// Windows refuses to replace a file another is reading: the one
		// there is the same picture, made by the other.
		if _, there := os.Stat(dst); there == nil && errors.As(err, new(*os.LinkError)) {
			return nil
		}
	}
	return err
}

// placing is held while a picture is put in its place, never while it is made.
var placing sync.Mutex

// developedQuality is that of a raw file's developed picture, which every
// other picture of it is made from: 8 bits, as an edit's input is (docs/edit.md).
const developedQuality = 95

// Develop writes at dst the raw file src developed (package raw), turned as
// its EXIF says, long pixels on its long side at most, 0 for all: from then
// on its pictures are made from it as from a JPEG, which the look is fitted
// to: one with no embedded JPEG is not developed. A film negative, with its bounds, is
// printed instead, and the look is not its. In the background, at the lowest
// priority the system has.
func Develop(ctx context.Context, src, dst string, long int, negative *raw.Bounds, background bool) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("developing %s: %v", src, r)
		}
	}()
	if negative != nil {
		img, meta, err := raw.Develop(ctx, src, raw.Negative.For(long), background)
		if err != nil {
			return err
		}
		return Print(src, dst, img, meta, *negative, long)
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	jpg, err := preview(ctx, f, src, 0)
	if err != nil {
		return err
	}
	// Decoded while the helper decodes the raw data.
	var preview image.Image
	decoded := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				decoded <- fmt.Errorf("decoding the JPEG of %s: %v", src, r)
			}
		}()
		var err error
		preview, err = decodeJPEG(jpg)
		decoded <- err
	}()
	img, meta, err := raw.Develop(ctx, src, raw.Developed.For(long), background)
	if err = errors.Join(err, <-decoded); err != nil {
		return err
	}
	pic, err := raw.Picture(img, meta, preview, long)
	if err != nil {
		return err
	}
	return save(dst, upright(pic, library.Orientation(src)), developedQuality, true)
}

// Print writes at dst the print, with the bounds b, of img, the film
// negative src decoded as one, as Develop does.
func Print(src, dst string, img *raw.Image, meta *raw.Meta, b raw.Bounds, long int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("printing %s: %v", src, r)
		}
	}()
	return save(dst, upright(raw.Positive(img, meta, b, long), library.Orientation(src)), developedQuality, true)
}

// Short says whether src has fewer pixels than the edit e, drawn at size,
// uses: what it keeps of src is smaller than size.
func Short(src string, size int, e edit.Edit) bool {
	w, h := Dimensions(src)
	if w == 0 {
		return false
	}
	kw, kh := e.Size(w, h)
	return max(kw, kh) < max(size, minDrawn)
}

// minDrawn is the long edge an edit is drawn at, at least. Off the edit drawn
// on the whole of 12 MP, smooth, by strong tools: 3 of 255 at most at 256, 512,
// 1024 and whole; with noise or texture, 512 and 1024 are half as far off as
// 256 and the whole, which are scaled in one step (measured 2026-11-25).
const minDrawn = 2 * Size

// drawnFrom is how large the whole of src is to be, for what the edit e keeps
// of it to be size. Past Size: the camera's thumbnail is not read.
func drawnFrom(src string, size int, e edit.Edit) int {
	w, h := Dimensions(src)
	size = max(size, minDrawn)
	long := max(w, h)
	if long == 0 {
		return size
	}
	kw, kh := e.Size(w, h)
	kept := max(kw, kh)
	return max(min((long*size+kept-1)/kept, long), Size+1)
}

// Dimensions are the pixels of the photo at path as it is shown, turned as
// its EXIF says; 0 for what no decoder here reads, a video included, or does
// not survive.
func Dimensions(path string) (w, h int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	defer func() {
		if recover() != nil {
			w, h = 0, 0
		}
	}()
	// The decoder of a HEIC turns it already.
	if library.IsHEIC(path) {
		if c, err := heic.DecodeConfig(f); err == nil {
			return c.Width, c.Height
		}
		// A JPEG saved with the wrong name.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return 0, 0
		}
	}
	c, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	if library.Orientation(path) >= 5 {
		return c.Height, c.Width
	}
	return c.Width, c.Height
}

// Kept are the hashes whose picture Path keeps in cacheDir, with its file:
// read from its folders, not asked one by one.
func Kept(cacheDir string) map[string]fs.DirEntry {
	kept := map[string]fs.DirEntry{}
	folders, _ := os.ReadDir(cacheDir)
	for _, f := range folders {
		files, _ := os.ReadDir(filepath.Join(cacheDir, f.Name()))
		for _, file := range files {
			if hash, ok := strings.CutSuffix(file.Name(), ext(cacheDir)); ok {
				kept[hash] = file
			}
		}
	}
	return kept
}

// tiffSlot is the one TIFF decoded at a time.
var tiffSlot = make(chan struct{}, 1)

// decode is the picture of src, size large or more, and what its colours are.
func decode(ctx context.Context, src string, size int) (image.Image, *profile, error) {
	ext := strings.ToLower(filepath.Ext(src))
	if library.IsVideo(src) {
		img, err := frame(ctx, src, "scale='min("+strconv.Itoa(size)+",iw)':-2")
		return img, nil, err
	}
	// A Photoshop file is the picture Photoshop flattened its layers into,
	// which ffmpeg reads, its long edge size. One it cannot read (a fifth
	// channel, measured 01/12) is the small JPEG Photoshop keeps in it, as
	// its file browser shows it; with none, there is no decoder here.
	if ext == ".psd" {
		n := strconv.Itoa(size)
		img, err := frame(ctx, src, "scale="+n+":"+n+":force_original_aspect_ratio=decrease")
		if err == nil {
			return img, nil, nil
		}
		if small, ok := psdThumbnail(src); ok {
			return small, nil, nil
		}
		return nil, nil, fmt.Errorf("%w: %w", ErrNoDecoder, err)
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	colours := profileOf(f, src)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, nil, err
	}
	// The camera's thumbnail does not say its colours, where the photo's are
	// not sRGB.
	if colours == nil {
		if img := embedded(f, src, size); img != nil {
			return img, nil, nil
		}
	}
	if raw.Is(src) {
		jpg, err := preview(ctx, f, src, size)
		if err == nil {
			img, err := decodeJPEG(jpg)
			return img, colours, err
		}
		// Another make's, with no helper or no JPEG in it, as a DNG of
		// Android's: the TIFF it is, its first picture the camera's small one.
		if !errors.Is(err, ErrNoDecoder) || strings.EqualFold(ext, ".raf") {
			return nil, nil, err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, nil, err
		}
	}
	if library.IsHEIC(src) {
		data := readHEIC(src)
		if img, own := smallHEIC(src, data, size); img != nil {
			return img, own, nil
		}
		if img := gridHEIC(ctx, data, size); img != nil {
			return img, heicProfile(data), nil
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if img, err := heic.Decode(f); err == nil {
			return img, heicProfile(data), nil
		}
		// A JPEG saved with the wrong name.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, nil, err
		}
	}
	// A scan is decoded whole, up to 8 bytes a pixel: one at a time.
	if raw.IsTIFF(src) {
		select {
		case tiffSlot <- struct{}{}:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		defer func() { <-tiffSlot }()
		// Scrolled past while it waited.
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
	}
	img, err := Decode(f)
	if errors.Is(err, image.ErrFormat) {
		return nil, nil, fmt.Errorf("%w: %s", ErrNoDecoder, ext)
	}
	switch img.(type) {
	case *image.CMYK, *image.Gray, *image.Gray16: // not the three colours of a profile
		colours = nil
	}
	return img, colours, err
}

// Decode is the picture f holds, as a photo's is decoded here (decodeAs).
func Decode(f io.ReadSeeker) (image.Image, error) {
	c, format, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if raw.TooLarge(c.Width, c.Height) {
		return nil, fmt.Errorf("size %dx%d", c.Width, c.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return decodeAs(f, c, format)
}

// decodeJPEG is the picture of the JPEG b holds, up to its end (jpegEnd).
// jpegn gives the same pixels as image/jpeg in a third of the time, 74 ms
// against 206 (median of 59 photos of a real library, 10/12), and a file cut
// short as far as it goes, flat below, as every viewer shows it, where
// image/jpeg fails. One jpegn refuses and image/jpeg reads (a baseline scan
// saying another spectral end) is image/jpeg's.
func decodeJPEG(b []byte) (image.Image, error) {
	if n := jpegEnd(b); n > 0 {
		b = b[:n]
	}
	if img, err := jpegn.Decode(bytes.NewReader(b)); err == nil {
		return img, nil
	}
	return jpeg.Decode(bytes.NewReader(b))
}

// jpegEnd is the length of the JPEG b starts with, through its EOI marker, or
// 0 when it has none. The segments before the first scan are skipped by their
// lengths, so a thumbnail's EOI inside them is not taken; inside a scan a
// 0xFF of the data is followed by 0, so the first FF D9 after it is the end,
// whatever follows (a motion photo's video, a camera's trailer).
func jpegEnd(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xff; {
		switch m := b[i+1]; {
		case m == 0xff: // fill
			i++
		case m == 0xda: // the first scan
			if j := bytes.Index(b[i:], []byte{0xff, 0xd9}); j >= 0 {
				return i + j + 2
			}
			return 0
		case m == 0x01 || m >= 0xd0 && m <= 0xd7: // no length
			i += 2
		default:
			i += 2 + int(binary.BigEndian.Uint16(b[i+2:]))
		}
	}
	return 0
}

// decodeAs is the picture r holds, which image.DecodeConfig said is c, of
// format.
func decodeAs(r io.ReadSeeker, c image.Config, format string) (image.Image, error) {
	switch format {
	case "jpeg":
		b, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		return decodeJPEG(b)
	case "webp":
		// An animation, its first frame alone, as RGB: all of them, RGBA, would
		// take its size times its frames.
		if c.ColorModel == color.RGBAModel {
			return webp.Decode(r)
		}
		// As RGB by libwebp: its planes are of limited range, which an
		// image.YCbCr takes as full, greying a red of 200 to 190.
		all, err := webp.DecodeAll(r)
		if err != nil {
			return nil, err
		}
		return all.Image[0], nil
	case "tiff":
		return raw.DecodeTIFF(r)
	}
	img, _, err := image.Decode(r)
	return img, err
}

// preview is the JPEG the camera embedded in the raw file f, at src, long
// pixels on its long side if it has one so, 0 for its largest (raw.Preview):
// a RAF's, its only one, read here, every other make's by the helper.
func preview(ctx context.Context, f *os.File, src string, long int) ([]byte, error) {
	if strings.EqualFold(filepath.Ext(src), ".raf") {
		return rafPreview(f)
	}
	jpg, err := raw.Preview(ctx, src, long)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %w", ErrNoDecoder, err)
	}
	return jpg, nil
}

// rafPreview is the JPEG a Fujifilm RAF carries of its photo, at full size:
// its offset and length are at 84 and 88 of the file's header, big-endian.
// The raw data itself is not developed.
func rafPreview(f *os.File) ([]byte, error) {
	var head [92]byte
	if _, err := f.ReadAt(head[:], 0); err != nil || !bytes.HasPrefix(head[:], []byte("FUJIFILMCCD-RAW")) {
		return nil, fmt.Errorf("%w: not a RAF", ErrNoDecoder)
	}
	at, n := int64(binary.BigEndian.Uint32(head[84:])), int64(binary.BigEndian.Uint32(head[88:]))
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if at < int64(len(head)) || n == 0 || at+n > info.Size() {
		return nil, fmt.Errorf("%w: a RAF with no preview", ErrNoDecoder)
	}
	jpg := make([]byte, n)
	if _, err := f.ReadAt(jpg, at); err != nil {
		return nil, err
	}
	return jpg, nil
}

// embedded is the thumbnail the camera wrote in the JPEG f, when it is as
// large as asked and of the photo's shape: a photo cropped or turned since by
// a program that left it behind is another. It is read in 5 ms where decoding
// 12 MP takes 350 and 26 MP a second; the 491 large enough in a real library
// are all the photo.
// shortcut: an edit that kept the shape and left the old thumbnail shows the
// photo as it was, in the grid only; decode the photo if one is ever met.
func embedded(f io.ReadSeeker, src string, size int) image.Image {
	if size > Size {
		return nil
	}
	whole, err := jpeg.DecodeConfig(f)
	if _, back := f.Seek(0, io.SeekStart); err != nil || back != nil {
		return nil
	}
	if whole.Width == 0 || whole.Height == 0 {
		return nil
	}
	exif, flashPix := library.EmbeddedThumbnails(src)
	if img := cameras(exif, size); img != nil {
		if sameShape(img, whole.Width, whole.Height) {
			return img
		}
	}
	// Bars are looked for only here: the dark top of a night photo, cropped
	// since, is not one.
	if img := cameras(flashPix, size); img != nil {
		if img = unbarred(img, whole.Width, whole.Height); img != nil && max(img.Bounds().Dx(), img.Bounds().Dy()) >= size {
			return img
		}
	}
	return nil
}

// smallHEIC is the own thumbnail of the HEIC data, at src, as embedded is a
// JPEG's, and what its colours are.
func smallHEIC(src string, data []byte, size int) (image.Image, *profile) {
	if size > Size {
		return nil, nil
	}
	img, colours := heicThumbnail(data)
	if img == nil || max(img.Bounds().Dx(), img.Bounds().Dy()) < size {
		return nil, nil
	}
	if w, h := Dimensions(src); w == 0 || !sameShape(img, w, h) {
		return nil, nil
	}
	return img, colours
}

// sameShape says whether img has the shape of w by h, within two of its own
// pixels: cameras round.
func sameShape(img image.Image, w, h int) bool {
	b := img.Bounds()
	off := b.Dx()*h - b.Dy()*w
	return max(off, -off) <= 2*max(w, h)
}

// cameras is the thumbnail data decoded: as large as asked, and no larger
// than a camera makes one.
func cameras(data []byte, size int) image.Image {
	b, err := jpeg.DecodeConfig(bytes.NewReader(data))
	// One cut short is not taken: the photo itself shows whole.
	if long := max(b.Width, b.Height); err != nil || long < size || long > 4*Size || jpegEnd(data) == 0 {
		return nil
	}
	img, err := decodeJPEG(data)
	if err != nil {
		return nil
	}
	return img
}

// unbarred is the part of img with the shape of w by h, when all around it
// is black bars, or nothing; else nil.
func unbarred(img image.Image, w, h int) image.Image {
	b := img.Bounds()
	in := b
	if height := b.Dx() * h / w; height < b.Dy() {
		in.Min.Y += (b.Dy() - height + 1) / 2
		in.Max.Y = in.Min.Y + height
	} else {
		width := b.Dy() * w / h
		in.Min.X += (b.Dx() - width + 1) / 2
		in.Max.X = in.Min.X + width
	}
	if in == b {
		return img
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			// A pixel either side of the edge is of both.
			if (image.Point{X: x, Y: y}).In(in.Inset(-1)) {
				continue
			}
			if g := color.GrayModel.Convert(img.At(x, y)).(color.Gray); g.Y > black {
				return nil
			}
		}
	}
	cut, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil
	}
	return cut.SubImage(in.Inset(1))
}

// black is the brightest a black bar is, JPEG's noise included: 33 the
// brightest of 38 measured.
const black = 40

// frame is a video's first frame, or a picture's, from ffmpeg, scaled by
// scale, an ffmpeg scale filter's first part.
func frame(ctx context.Context, src, scale string) (image.Image, error) {
	ffmpeg, err := raw.Program("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("%w: it needs ffmpeg", ErrNoDecoder)
	}
	// A JPEG is BT.601, full range; HD video is BT.709, which ffmpeg leaves.
	cmd := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-i", src,
		"-frames:v", "1", "-vf", scale+":out_color_matrix=bt601:out_range=full", "-f", "image2pipe", "-vcodec", "mjpeg", "-")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg: %w", err)
	}
	img, err := decodeJPEG(out)
	if err != nil {
		return nil, fmt.Errorf("ffmpeg: %w", err)
	}
	return img, nil
}

// fit scales img so its long edge is size. ApproxBiLinear, not CatmullRom:
// on a 12 MP photo it takes 3 ms instead of 800 (measured 2026-10-03), and at
// 256 pixels the difference does not show.
func fit(img image.Image, size int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= size && h <= size {
		return img
	}
	if w >= h {
		w, h = size, max(1, h*size/w)
	} else {
		w, h = max(1, w*size/h), size
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	inStrips(h, func(from, to int) {
		strip := dst.SubImage(image.Rect(0, from, w, to)).(*image.RGBA)
		draw.ApproxBiLinear.Scale(strip, dst.Bounds(), img, b, draw.Src, nil)
	})
	return dst
}

// inStrips does the h lines of a picture in strips, one a core: the pixels are
// the same.
func inStrips(h int, do func(from, to int)) {
	var wg sync.WaitGroup
	var failed atomic.Value
	strips := min(h, runtime.GOMAXPROCS(0))
	for i := range strips {
		wg.Go(func() {
			// Make cannot recover it in here: it is handed over.
			defer func() {
				if r := recover(); r != nil {
					failed.Store(fmt.Sprint(r))
				}
			}()
			do(h*i/strips, h*(i+1)/strips)
		})
	}
	wg.Wait()
	if r := failed.Load(); r != nil {
		panic(r)
	}
}

// upright turns img as the EXIF orientation says.
func upright(img image.Image, orientation int) image.Image {
	if orientation <= 1 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	src := rgba(img)
	swap := orientation >= 5
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if swap {
		out = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch orientation {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			from, to := src.PixOffset(b.Min.X+x, b.Min.Y+y), out.PixOffset(nx, ny)
			copy(out.Pix[to:to+4], src.Pix[from:from+4])
		}
	}
	return out
}

// rgba is img, or a copy of it, as an RGBA.
func rgba(img image.Image) *image.RGBA {
	if out, ok := img.(*image.RGBA); ok {
		return out
	}
	b := img.Bounds()
	out := image.NewRGBA(b)
	draw.Draw(out, b, img, b.Min, draw.Src)
	return out
}

// UprightShares is the rectangle r (x0, y0, x1, y1 in shares) of a picture as
// its file has it, in the picture turned as orientation says, as upright
// turns it.
func UprightShares(r [4]float64, orientation int) [4]float64 {
	at := func(x, y float64) (float64, float64) {
		switch orientation {
		case 2:
			return 1 - x, y
		case 3:
			return 1 - x, 1 - y
		case 4:
			return x, 1 - y
		case 5:
			return y, x
		case 6:
			return 1 - y, x
		case 7:
			return 1 - y, 1 - x
		case 8:
			return y, 1 - x
		}
		return x, y
	}
	ax, ay := at(r[0], r[1])
	bx, by := at(r[2], r[3])
	return [4]float64{min(ax, bx), min(ay, by), max(ax, bx), max(ay, by)}
}

// psdThumbnail is the JPEG thumbnail a Photoshop file keeps among its image
// resources (ID 1036, Photoshop 5 and later: a 28-byte header, then the
// JPEG), as Adobe's file format specification lays them out: the header,
// the colour mode data, then the resources, each "8BIM", its ID, a Pascal
// name padded to even, its size and its data, padded to even.
//
// Only the resources are read, a few MB at most: the files that come here
// are those ffmpeg refused, often a professional's of a gigabyte or two.
func psdThumbnail(src string) (image.Image, bool) {
	f, err := os.Open(src)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	be := binary.BigEndian
	head := make([]byte, 30)
	if _, err := io.ReadFull(f, head); err != nil || string(head[:4]) != "8BPS" {
		return nil, false
	}
	// Past the colour mode data, the resources' length, then the resources.
	if _, err := f.Seek(int64(be.Uint32(head[26:30])), io.SeekCurrent); err != nil {
		return nil, false
	}
	size := make([]byte, 4)
	if _, err := io.ReadFull(f, size); err != nil {
		return nil, false
	}
	const most = 8 << 20
	n := be.Uint32(size)
	if n > most {
		n = most
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, false
	}
	at, end := 0, len(data)
	for at+12 <= end && string(data[at:at+4]) == "8BIM" {
		id := be.Uint16(data[at+4 : at+6])
		at += 6 + (int(data[at+6])+2)&^1
		if at+4 > end {
			break
		}
		n := int(be.Uint32(data[at : at+4]))
		at += 4
		if at+n > end {
			break
		}
		if id == 1036 && n > 28 {
			// A thumbnail, a few hundred pixels: a damaged one claiming more
			// is not decoded.
			jpg := data[at+28 : at+n]
			if c, err := jpeg.DecodeConfig(bytes.NewReader(jpg)); err != nil || max(c.Width, c.Height) > 1024 {
				return nil, false
			}
			img, err := decodeJPEG(jpg)
			return img, err == nil
		}
		at += n + n&1
	}
	return nil, false
}
