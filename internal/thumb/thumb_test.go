// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package thumb

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gen2brain/jpegn"
	"github.com/gen2brain/webp"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"

	"github.com/ruvido/homewend/internal/edit"
	"github.com/ruvido/homewend/internal/raw"
)

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, img)
}

func TestMakeFitsTheLongEdge(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "wide.png")
	writePNG(t, src, 3000, 1500)
	// The grid's thumbnail and the viewer's preview, each at its own size.
	for _, size := range []int{Size, PreviewSize} {
		dst := Path(filepath.Join(dir, "cache", strconv.Itoa(size)), "abcdef")
		if err := Make(context.Background(), src, dst, size, edit.Edit{}); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(dst)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpeg.DecodeConfig(f)
		f.Close()
		if err != nil || cfg.Width != size || cfg.Height != size/2 {
			t.Fatalf("got %dx%d, %v; want %dx%d", cfg.Width, cfg.Height, err, size, size/2)
		}
		if filepath.Base(filepath.Dir(dst)) != "ab" {
			t.Fatalf("not filed by hash: %s", dst)
		}
	}
}

// Two who ask for a picture not made yet both make it: the second leaves the
// first's in place, which may be being read.
func TestAPictureThereStays(t *testing.T) {
	dir := t.TempDir()
	src, dst, small := filepath.Join(dir, "a.png"), filepath.Join(dir, "made.jpg"), filepath.Join(dir, "small.webp")
	writePNG(t, src, 30, 20)
	stat := func() (files [2]os.FileInfo) {
		if err := Make(context.Background(), src, dst, Size, edit.Edit{}, small); err != nil {
			t.Fatal(err)
		}
		for i, path := range []string{dst, small} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			os.SameFile(info, info) // on Windows, which file it is, asked now
			files[i] = info
		}
		return files
	}
	was := stat()
	for i, now := range stat() {
		if !os.SameFile(was[i], now) {
			t.Errorf("%s was replaced", now.Name())
		}
	}
}

// In a folder of a phone's copies the picture is a WebP, of the same size,
// and found there as a JPEG is in the window's.
func TestAPhonesCopyIsAWebP(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "wide.png")
	writePNG(t, src, 3000, 1500)
	folder := filepath.Join(dir, WebP+"thumbs")
	dst := Path(folder, "abcdef")
	if filepath.Ext(dst) != ".webp" {
		t.Fatalf("kept as %s", dst)
	}
	if err := Make(context.Background(), src, dst, Size, edit.Edit{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "webp" || cfg.Width != Size || cfg.Height != Size/2 {
		t.Fatalf("got %s %dx%d, %v; want a webp %dx%d", format, cfg.Width, cfg.Height, err, Size, Size/2)
	}
	if kept := Kept(folder); len(kept) != 1 || kept["abcdef"] == nil {
		t.Errorf("kept %v", kept)
	}
	// A WebP photo keeps its colours: a red of 200 is not greyed.
	red := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(red, red.Bounds(), &image.Uniform{color.RGBA{200, 0, 0, 255}}, image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := webp.Encode(&b, red, webp.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	photo := filepath.Join(dir, "red.webp")
	os.WriteFile(photo, b.Bytes(), 0o644)
	out := filepath.Join(dir, "red.jpg")
	if err := Make(context.Background(), photo, out, Size, edit.Edit{}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := color.RGBAModel.Convert(img.At(32, 32)).(color.RGBA); got.R < 195 || got.G > 5 || got.B > 5 {
		t.Errorf("a red WebP drawn %v", got)
	}
}

// A phone's small copy asked with a larger picture is drawn from its decode:
// Size, as it came, whatever the edit.
func TestMakeWritesASmallCopyFromTheSameDecode(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "wide.png")
	writePNG(t, src, 3000, 1500)
	square, err := edit.Parse([]byte(`{"adjust":{},"tools":2,"crop":{"turns":0,"flip":false,"angle":0,"x":0,"y":0,"w":0.5,"h":1,"shape":"Free"}}`))
	if err != nil {
		t.Fatal(err)
	}
	dst, small := filepath.Join(dir, "screen.webp"), Path(filepath.Join(dir, WebP+"thumbs"), "abcdef")
	if err := Make(context.Background(), src, dst, 1000, square, small); err != nil {
		t.Fatal(err)
	}
	for file, size := range map[string]image.Point{dst: {1000, 1000}, small: {Size, Size / 2}} {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		c, format, err := image.DecodeConfig(f)
		f.Close()
		if err != nil || format != "webp" || c.Width != size.X || c.Height != size.Y {
			t.Errorf("%s: %s %dx%d, %v; want a webp %v", filepath.Base(file), format, c.Width, c.Height, err, size)
		}
	}
}

// An animated WebP is drawn from its first frame alone.
func TestAnAnimatedWebPIsItsFirstFrame(t *testing.T) {
	var frames []image.Image
	for _, c := range []color.RGBA{{200, 0, 0, 255}, {0, 0, 200, 255}, {0, 200, 0, 255}} {
		img := image.NewRGBA(image.Rect(0, 0, 64, 48))
		draw.Draw(img, img.Bounds(), &image.Uniform{c}, image.Point{}, draw.Src)
		frames = append(frames, img)
	}
	var b bytes.Buffer
	if err := webp.EncodeAll(&b, &webp.WEBP{Image: frames, Delay: []int{100, 100, 100}}, webp.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	// Told an animation by its colours: its frames are RGBA.
	if c, _, err := image.DecodeConfig(bytes.NewReader(b.Bytes())); err != nil || c.ColorModel != color.RGBAModel {
		t.Fatalf("not an animation: %v", err)
	}
	src := filepath.Join(t.TempDir(), "moving.webp")
	os.WriteFile(src, b.Bytes(), 0o644)
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := color.RGBAModel.Convert(img.At(32, 24)).(color.RGBA); got.R < 190 || got.B > 10 {
		t.Errorf("drawn %v, want the first frame's red", got)
	}
}

// A screen copy's short side is the screen's, upright or turned; a panorama
// stops at PreviewSize, and a file with no size read here is taken as 16:9.
func TestScreenLongFitsTheShortSide(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		w, h, short, long int
	}{
		// Of the photo, only its shape counts: they are small, to be quick.
		{300, 400, 1080, 1440}, // a portrait on a 1080-wide screen
		{400, 300, 1080, 1440}, // a landscape on it, turned
		{300, 200, 1440, 2160},
		{1000, 667, 300, 450}, // rounded up: fitted, 300 high, not 299
		{1200, 300, 1080, PreviewSize},
		{0, 0, 1080, 1920},
	} {
		src := filepath.Join(dir, "none.mp4")
		if c.w > 0 {
			src = filepath.Join(dir, strconv.Itoa(c.w)+"x"+strconv.Itoa(c.h)+".png")
			writePNG(t, src, c.w, c.h)
		}
		if got := ScreenLong(src, c.short); got != c.long {
			t.Errorf("%dx%d for %d: %d; want %d", c.w, c.h, c.short, got, c.long)
		}
	}
	// Made at that, the short side is the screen's.
	src := filepath.Join(dir, "1000x667.png")
	dst := Path(filepath.Join(dir, "cache"), "abcdef")
	if err := Make(context.Background(), src, dst, ScreenLong(src, 300), edit.Edit{}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if cfg, err := jpeg.DecodeConfig(f); err != nil || cfg.Height != 300 {
		t.Errorf("made %dx%d, %v; want 300 high", cfg.Width, cfg.Height, err)
	}
}

func TestUnknownFormat(t *testing.T) {
	src := filepath.Join(t.TempDir(), "x.txt")
	os.WriteFile(src, []byte("hello"), 0o644)
	if err := Make(context.Background(), src, src+".jpg", Size, edit.Edit{}); !errors.Is(err, ErrNoDecoder) {
		t.Fatalf("got %v", err)
	}
}

func TestUprightTurnsSix(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	out := upright(img, 6) // rotate 90° clockwise
	if b := out.Bounds(); b.Dx() != 2 || b.Dy() != 4 {
		t.Fatalf("bounds %v", b)
	}
	if r, _, _, _ := out.At(1, 0).RGBA(); r == 0 {
		t.Fatal("top-left did not move to top-right")
	}
}

// withThumbnail is a JPEG of w by h in one grey, its EXIF carrying a white
// thumbnail of tw by th.
func withThumbnail(t *testing.T, w, h, tw, th int) string {
	t.Helper()
	picture := func(w, h int, c color.Color) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, nil); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	small := picture(tw, th, color.White)
	le := binary.LittleEndian
	tiff := append([]byte("II*\x00"), 8, 0, 0, 0) // IFD0 at 8
	tiff = append(tiff, 0, 0)                     // empty
	tiff = le.AppendUint32(tiff, 14)              // IFD1 at 14
	tiff = le.AppendUint16(tiff, 2)
	for _, e := range [][2]uint32{{0x0201, 44}, {0x0202, uint32(len(small))}} {
		tiff = le.AppendUint16(tiff, uint16(e[0]))
		tiff = le.AppendUint16(tiff, 4)
		tiff = le.AppendUint32(tiff, 1)
		tiff = le.AppendUint32(tiff, e[1])
	}
	tiff = append(le.AppendUint32(tiff, 0), small...)
	exif := append([]byte("Exif\x00\x00"), tiff...)
	whole := picture(w, h, color.Gray{100})
	file := append([]byte{0xff, 0xd8, 0xff, 0xe1}, binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2))...)
	file = append(append(file, exif...), whole[2:]...)
	path := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The camera's own thumbnail is used when it is the photo's, large enough;
// never for the viewer's picture.
func TestTheCamerasThumbnail(t *testing.T) {
	for _, c := range []struct {
		name         string
		w, h, tw, th int
		size         int
		used         bool
	}{
		{"its own", 1024, 768, 512, 384, Size, true},
		{"rounded", 4128, 3096, 504, 378, Size, true},
		{"of another shape", 768, 768, 512, 384, Size, false},
		{"too small", 1024, 768, 160, 120, Size, false},
		{"for the viewer", 1024, 768, 512, 384, PreviewSize, false},
	} {
		dst := filepath.Join(t.TempDir(), "out.jpg")
		if err := Make(context.Background(), withThumbnail(t, c.w, c.h, c.tw, c.th), dst, c.size, edit.Edit{}); err != nil {
			t.Fatal(c.name, err)
		}
		f, err := os.Open(dst)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		r, _, _, _ := img.At(5, 5).RGBA()
		if used := r > 0xc000; used != c.used {
			t.Errorf("%s: used %v, want %v", c.name, used, c.used)
		}
	}
}

// withStream is a JPEG of w by h in one grey with a FlashPix thumbnail, in
// two pieces, of 320 by 240: white, between bars of bar where it is wider
// than the photo's shape. With no thumbnail, none.
func withStream(t *testing.T, w, h int, bar color.Color, some bool) string {
	t.Helper()
	encode := func(img image.Image) []byte {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	big := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(big, big.Bounds(), image.NewUniform(color.Gray{100}), image.Point{}, draw.Src)
	whole := encode(big)
	file := []byte{0xff, 0xd8}
	if some {
		img := image.NewRGBA(image.Rect(0, 0, 320, 240))
		draw.Draw(img, img.Bounds(), image.NewUniform(bar), image.Point{}, draw.Src)
		high := 320 * h / w
		top := (240 - high + 1) / 2
		draw.Draw(img, image.Rect(0, top, 320, top+high), image.NewUniform(color.White), image.Point{}, draw.Src)
		stream := append(make([]byte, 47), encode(img)...)
		for at := 0; at < len(stream); at += 900 {
			head := binary.BigEndian.AppendUint32([]byte("FPXR\x00\x00\x02\x00\x02"), uint32(at))
			piece := append(head, stream[at:min(at+900, len(stream))]...)
			file = append(file, 0xff, 0xe2)
			file = binary.BigEndian.AppendUint16(file, uint16(len(piece)+2))
			file = append(file, piece...)
		}
	}
	path := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(path, append(file, whole[2:]...), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A camera's thumbnail has black bars where it is not of the photo's shape:
// they are cut, to the last line. With none, or with something else than
// bars, the photo is read whole.
func TestNoBarsInAThumbnail(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h int
		bar  color.Color
		some bool
		used bool
	}{
		{"3:2 between black bars", 1500, 1000, color.Black, true, true},
		{"16:9 between black bars", 1600, 900, color.Black, true, true},
		{"not black: a picture of another shape", 1500, 1000, color.Gray{90}, true, false},
		{"no thumbnail", 1500, 1000, nil, false, false},
	} {
		dst := filepath.Join(t.TempDir(), "out.jpg")
		if err := Make(context.Background(), withStream(t, c.w, c.h, c.bar, c.some), dst, Size, edit.Edit{}); err != nil {
			t.Fatal(c.name, err)
		}
		f, err := os.Open(dst)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		b := img.Bounds()
		least, most := 100, 100
		if c.used {
			least, most = 240, 255
		}
		for y := b.Min.Y; y < b.Max.Y; y++ {
			g := int(color.GrayModel.Convert(img.At(b.Dx()/2, y)).(color.Gray).Y)
			if g < least-3 || g > most+3 {
				t.Errorf("%s: line %d is %d", c.name, y, g)
			}
		}
		if shape, want := float64(b.Dx())/float64(b.Dy()), float64(c.w)/float64(c.h); shape < want*0.97 || shape > want*1.03 {
			t.Errorf("%s: shape %.2f, want %.2f", c.name, shape, want)
		}
	}
}

// A JPEG that says it is 0 wide is a file with no picture, whatever its
// thumbnail.
func TestANoWidePhoto(t *testing.T) {
	path := withStream(t, 1500, 1000, color.Black, true)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.LastIndex(b, []byte{0xff, 0xc0})
	b[at+7], b[at+8] = 0, 0
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Make(context.Background(), path, filepath.Join(t.TempDir(), "out.jpg"), Size, edit.Edit{}); err == nil {
		t.Error("made one")
	}
}

// What phones and cameras record has a picture: ffmpeg's testsrc2, a frame of
// each kind of video.
func TestEveryKindOfVideoHasAPicture(t *testing.T) {
	if _, err := raw.Program("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	videos, err := filepath.Glob("testdata/videos/*")
	if err != nil || len(videos) == 0 {
		t.Fatal("no videos", err)
	}
	for _, src := range videos {
		img, _, err := decode(t.Context(), src, 128)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(src), err)
			continue
		}
		if b := img.Bounds(); b.Dx() != 128 || b.Dy() != 96 {
			t.Errorf("%s: %v, want 128×96", filepath.Base(src), b)
		}
		if got := color.RGBAModel.Convert(img.At(40, 90)).(color.RGBA); far(got.R, 0, 12) || far(got.G, 255, 12) || far(got.B, 0, 12) {
			t.Errorf("%s: %v, want green", filepath.Base(src), got)
		}
	}
}

// A video's frame has its colours, whatever matrix and range they are in.
func TestAVideosColours(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	for _, c := range []struct{ matrix, levels string }{
		{"bt709", "tv"}, {"bt709", "pc"}, {"smpte170m", "tv"}, {"bt2020nc", "tv"},
	} {
		src := filepath.Join(t.TempDir(), "a.mkv")
		out, err := exec.CommandContext(t.Context(), ffmpeg, "-v", "error",
			"-f", "lavfi", "-i", "color=c=0x00c000:s=1280x720:d=0.2",
			"-vf", "scale=out_color_matrix="+c.matrix+":out_range="+c.levels+",format=yuv420p",
			"-colorspace", c.matrix, "-color_range", c.levels, "-c:v", "ffv1", src).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		img, _, err := decode(t.Context(), src, Size)
		if err != nil {
			t.Fatal(err)
		}
		got := color.RGBAModel.Convert(img.At(50, 50)).(color.RGBA)
		if far(got.R, 0, 6) || far(got.G, 192, 6) || far(got.B, 0, 6) {
			t.Errorf("%s, %s: %v", c.matrix, c.levels, got)
		}
	}
}

// A picture whose header says more pixels than a photo has is refused
// before it is decoded: the memory is not given.
func TestAHugePictureIsRefused(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	// IHDR's width and height, then its CRC over type and data.
	binary.BigEndian.PutUint32(data[16:], 20000)
	binary.BigEndian.PutUint32(data[20:], 20000)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	src := filepath.Join(t.TempDir(), "huge.png")
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Make(context.Background(), src, filepath.Join(t.TempDir(), "out.jpg"), Size, edit.Edit{}); err == nil || !strings.Contains(err.Error(), "size 20000x20000") {
		t.Errorf("made: %v", err)
	}
}

// A TIFF waiting for the one decoded at a time is given up when it is no
// longer asked for.
func TestATIFFWaitingIsGivenUp(t *testing.T) {
	var b bytes.Buffer
	if err := tiff.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "scan.tif")
	if err := os.WriteFile(src, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	tiffSlot <- struct{}{}
	defer func() { <-tiffSlot }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Make(ctx, src, filepath.Join(t.TempDir(), "out.jpg"), Size, edit.Edit{}); !errors.Is(err, context.Canceled) {
		t.Errorf("made: %v", err)
	}
}

// psd is the smallest Photoshop file: w×h pixels of one colour, RGB, its
// channels one after the other, uncompressed.
func psd(w, h int, r, g, b byte) []byte {
	var out bytes.Buffer
	be := binary.BigEndian
	out.WriteString("8BPS")
	binary.Write(&out, be, uint16(1)) // version
	out.Write(make([]byte, 6))        // reserved
	binary.Write(&out, be, uint16(3)) // channels
	binary.Write(&out, be, uint32(h))
	binary.Write(&out, be, uint32(w))
	binary.Write(&out, be, uint16(8))   // bits a channel
	binary.Write(&out, be, uint16(3))   // RGB
	binary.Write(&out, be, [3]uint32{}) // no colour table, resources, layers
	binary.Write(&out, be, uint16(0))   // raw
	for _, v := range []byte{r, g, b} {
		out.Write(bytes.Repeat([]byte{v}, w*h))
	}
	return out.Bytes()
}

func TestAPhotoshopFileIsDrawn(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	src := filepath.Join(t.TempDir(), "a.psd")
	if err := os.WriteFile(src, psd(600, 300, 0, 160, 0), 0o644); err != nil {
		t.Fatal(err)
	}
	img, _, err := decode(t.Context(), src, 256)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 256 || b.Dy() != 128 {
		t.Errorf("%v, want 256×128", b)
	}
	if r, g, _, _ := img.At(10, 10).RGBA(); r>>8 > 20 || g>>8 < 140 {
		t.Errorf("colour %v, want green", img.At(10, 10))
	}
	bad := filepath.Join(t.TempDir(), "b.psd")
	if err := os.WriteFile(bad, []byte("8BPS not a picture"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := decode(t.Context(), bad, 256); !errors.Is(err, ErrNoDecoder) {
		t.Errorf("a file ffmpeg cannot read: %v, want no decoder", err)
	}
}

func TestAPhotoshopFileFfmpegCannotReadShowsItsOwnThumbnail(t *testing.T) {
	var small bytes.Buffer
	if err := jpeg.Encode(&small, image.NewRGBA(image.Rect(0, 0, 160, 120)), nil); err != nil {
		t.Fatal(err)
	}
	be := binary.BigEndian
	var res bytes.Buffer
	res.WriteString("8BIM")
	binary.Write(&res, be, uint16(1036))
	res.Write([]byte{0, 0}) // an empty name, padded to even
	binary.Write(&res, be, uint32(28+small.Len()))
	res.Write(make([]byte, 28))
	res.Write(small.Bytes())
	if res.Len()%2 == 1 {
		res.WriteByte(0)
	}
	// A header, its resources, and no picture after them.
	file := psd(600, 300, 0, 0, 0)[:26]
	file = be.AppendUint32(file, 0)
	file = be.AppendUint32(file, uint32(res.Len()))
	file = append(file, res.Bytes()...)
	src := filepath.Join(t.TempDir(), "a.psd")
	if err := os.WriteFile(src, file, 0o644); err != nil {
		t.Fatal(err)
	}
	img, _, err := decode(t.Context(), src, 256)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 160 || b.Dy() != 120 {
		t.Errorf("%v, want the 160×120 thumbnail", b)
	}
}

// A JPEG cut short shows as far as it goes, as every viewer shows it. One
// followed by more, as a motion photo's video, ends at its own EOI, not at a
// thumbnail's inside it.
func TestCutJPEGShowsWhatIsThere(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	whole := b.Bytes()
	full, err := decodeJPEG(whole)
	if err != nil {
		t.Fatal(err)
	}
	cut, err := decodeJPEG(whole[:len(whole)*6/10])
	if err != nil {
		t.Fatal("a cut JPEG: ", err)
	}
	if cut.Bounds() != full.Bounds() || cut.At(5, 2) != full.At(5, 2) {
		t.Errorf("its top is %v, not %v", cut.At(5, 2), full.At(5, 2))
	}
	// A camera's own picture cut short is not taken: the photo is there.
	if cameras(whole, 64) == nil || cameras(whole[:len(whole)*6/10], 64) != nil {
		t.Error("a camera's picture taken cut, or not taken whole")
	}
	// An APP1 holding a thumbnail's end, then the photo, then a video.
	app1 := append([]byte{0xff, 0xe1, 0, 6}, 0xff, 0xd9, 0xff, 0xd9)
	data := append(append(append([]byte{0xff, 0xd8}, app1...), whole[2:]...), "ftypmp42 video"...)
	if n, want := jpegEnd(data), len(app1)+len(whole); n != want {
		t.Errorf("ends at %d, not %d", n, want)
	}
	for _, d := range [][]byte{whole, data} {
		if _, err := decodeJPEG(d); err != nil {
			t.Error(err)
		}
	}
}

// A JPEG jpegn refuses and image/jpeg reads is decoded: a baseline scan whose
// spectral end says 0, not 63.
func TestJPEGRefusedByJpegnIsRead(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	sos := bytes.Index(data, []byte{0xff, 0xda})
	data[sos+5+2*int(data[sos+4])+1] = 0 // Se, after the components
	if _, err := jpegn.Decode(bytes.NewReader(data)); err == nil {
		t.Fatal("jpegn reads it: no case")
	}
	if img, err := decodeJPEG(data); err != nil || img.Bounds().Dx() != 40 {
		t.Errorf("%v", err)
	}
}

// A BMP is read by its content, whatever its name says.
func TestBMPDecodes(t *testing.T) {
	var b bytes.Buffer
	if err := bmp.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	img, err := Decode(bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 40 {
		t.Errorf("%v", img.Bounds())
	}
}
