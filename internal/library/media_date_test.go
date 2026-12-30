// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ruvido/homewend/internal/raw"
)

// movie is the smallest MP4 the date reader takes: a moov holding an mvhd
// whose creation time is created, in seconds since 1904 as the format counts.
func movie(created time.Time) []byte {
	mvhd := make([]byte, 108)
	binary.BigEndian.PutUint32(mvhd[0:], 108)
	copy(mvhd[4:], "mvhd")
	// version 0, no flags, then creation and modification time.
	if !created.IsZero() {
		seconds := uint32(created.Sub(time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)) / time.Second)
		binary.BigEndian.PutUint32(mvhd[12:], seconds)
		binary.BigEndian.PutUint32(mvhd[16:], seconds)
	}
	binary.BigEndian.PutUint32(mvhd[20:], 1000)       // timescale
	binary.BigEndian.PutUint32(mvhd[28:], 0x00010000) // rate 1.0
	binary.BigEndian.PutUint16(mvhd[32:], 0x0100)     // volume 1.0
	moov := make([]byte, 8)
	binary.BigEndian.PutUint32(moov[0:], uint32(8+len(mvhd)))
	copy(moov[4:], "moov")
	return append(moov, mvhd...)
}

func TestAVideoIsDatedByItsHeader(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Measured on a Samsung phone: 11:57:38 UTC, the end of a recording
	// started at 12:56:35 in Rome.
	ended := time.Date(2026, 2, 18, 11, 57, 38, 0, time.UTC)
	write(t, dir, "20260218_125635.mp4", movie(ended))
	when, source, ok := cameraDate(filepath.Join(dir, "20260218_125635.mp4"))
	// A camera's clock: the instant on this computer's clock.
	local := ended.In(time.Local)
	want := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), 0, time.UTC)
	if !ok || source != FromVideo || !when.Equal(want) {
		t.Fatalf("got %v %q %v, want %v from the video's header", when, source, ok, want)
	}
}

// box is an MP4 box of the type kind around payload.
func box(kind string, payload ...[]byte) []byte {
	b := make([]byte, 8)
	copy(b[4:], kind)
	for _, p := range payload {
		b = append(b, p...)
	}
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	return b
}

// iPhoneMovie is movie with the camera's clock under creationKey, in a
// QuickTime metadata box as an iPhone writes it.
func iPhoneMovie(ended time.Time, created string) []byte {
	be := func(n uint32) []byte { return binary.BigEndian.AppendUint32(nil, n) }
	hdlr := box("hdlr", make([]byte, 8), []byte("mdta"), make([]byte, 13))
	key := append(be(uint32(8+len(creationKey))), "mdta"+creationKey...)
	keys := box("keys", be(0), be(2), append(be(12), "mdtakey1"...), key)
	data := box("data", be(1), be(0), []byte(created))
	ilst := box("ilst", box(string(be(2)), data))
	moov := movie(ended)
	return append(box("ftyp", []byte("qt  "), be(0), []byte("qt  ")),
		box("moov", moov[8:], box("meta", hdlr, keys, ilst))...)
}

func TestAnIPhoneVideoKeepsTheCamerasClock(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("no timezone database")
	}
	was := time.Local
	time.Local = rome
	t.Cleanup(func() { time.Local = was })
	dir := t.TempDir()
	// Taken in New York at 20:40:31: in Rome it was 02:40 of the next day.
	ended := time.Date(2018, 11, 18, 1, 40, 34, 0, time.UTC)
	for name, created := range map[string]string{"colon.MOV": "2018-11-17T20:40:31-05:00", "IMG_0001.MOV": "2018-11-17T20:40:31-0500"} {
		write(t, dir, name, iPhoneMovie(ended, created))
		when, source, ok := cameraDate(filepath.Join(dir, name))
		if want := time.Date(2018, 11, 17, 20, 40, 31, 0, time.UTC); !ok || source != FromVideo || !when.Equal(want) {
			t.Errorf("%s: got %v %q %v, want %v, the photo's clock", name, when, source, ok, want)
		}
	}
	// A date that does not read leaves the header's.
	write(t, dir, "bad.MOV", iPhoneMovie(ended, "yesterday"))
	if when, _, ok := cameraDate(filepath.Join(dir, "bad.MOV")); !ok || !when.Equal(time.Date(2018, 11, 18, 2, 40, 34, 0, time.UTC)) {
		t.Errorf("got %v %v, want the header's time in Rome", when, ok)
	}
}

// Their films' header is on their own clock, not UTC's: read as UTC they were
// an hour or two after the photos of the same minute (#106).
func TestAFilmOfACameraWithNoZoneKeepsItsClock(t *testing.T) {
	was := time.Local
	time.Local = time.FixedZone("summer", 2*60*60)
	t.Cleanup(func() { time.Local = was })
	dir := t.TempDir()
	// The digits of the header, the end; a Fujifilm's EXIF says the start.
	ended := time.Date(2012, 9, 4, 23, 24, 0, 0, time.UTC)
	film := func(udta ...[]byte) []byte { return box("moov", movie(ended)[8:], box("udta", udta...)) }
	canon := func(model string) []byte {
		return film(box("CNCV", []byte("CanonAVC0002")), box("CNMN", append([]byte(model), make([]byte, 40)...)))
	}
	utc := time.Date(2012, 9, 5, 1, 24, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		film []byte
		want time.Time
	}{
		"DSCF1.MOV": {film(box("\xa9inf", []byte("\x00\x24\x00\x00FUJIFILM DIGITAL CAMERA FinePix X100")), box("MVTG", make([]byte, 16), []byte("\x07\x00FUJIFILM\x002012:09:04 23:21:56\x00"))), time.Date(2012, 9, 4, 23, 21, 56, 0, time.UTC)},
		"DSCF2.MOV": {film(box("MVTG", make([]byte, 16), []byte("no date"))), utc},
		"MVI_1.MOV": {canon("Canon EOS 5D Mark II"), ended},
		"MVI_2.MOV": {canon("Canon EOS R5"), utc}, // not measured: as the format says
		"other.MOV": {film(), utc},
	} {
		write(t, dir, name, c.film)
		if when, source, ok := cameraDate(filepath.Join(dir, name)); !ok || source != FromVideo || !when.Equal(c.want) {
			t.Errorf("%s: got %v %q %v, want %v", name, when, source, ok, c.want)
		}
	}
}

func TestAVideoWithNoDateHasNone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "clip.mov", movie(time.Time{}))
	if when, _, ok := cameraDate(filepath.Join(dir, "clip.mov")); ok {
		t.Errorf("dated %v, want none: zero is 1904, not a day anyone filmed", when)
	}
	write(t, dir, "broken.mp4", []byte("not a movie"))
	if _, _, ok := cameraDate(filepath.Join(dir, "broken.mp4")); ok {
		t.Error("a file that is not a movie got a date")
	}
}

// The camera's clock has no zone and is the clock of where the photo was
// taken: it is not moved, or New Year's Eve lands in the next year.
func TestNewYearsEveStaysInItsYear(t *testing.T) {
	t.Parallel()
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("no timezone database")
	}
	src := t.TempDir()
	write(t, src, "DCIM/IMG_1.JPG", exifPhoto("2018:12:31 23:30:00", "eve"))
	folder, err := ReadFolder(context.Background(), src, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanImport(context.Background(), src, folder, nil, PlanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Years) != 1 || plan.Years[0].Year != "2018" {
		t.Errorf("years %+v, want 2018", plan.Years)
	}

	out := t.TempDir()
	catalog, err := OpenCatalog(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	items := []Item{{Path: filepath.Join(src, "DCIM", "IMG_1.JPG"), Capture: DateOf(filepath.Join(src, "DCIM", "IMG_1.JPG"), "DCIM", "")}}
	if _, err := Organize(items, out, catalog, Options{Location: rome}, nil); err != nil {
		t.Fatal(err)
	}
	mustExist(t, filepath.Join(out, "2018", "12", "IMG_1.JPG"))
}

// A damaged HEIC has no date; it does not bring the import down. Measured:
// a meta box claiming more than the file holds made the decoder panic.
func TestADamagedHEICHasNoDate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	damaged := []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic" +
		"\x00\x00\x00\x01meta\x7f\xff\xff\xff\xff\xff\xff\xff")
	write(t, dir, "IMG_0001.HEIC", damaged)
	if when, _, ok := cameraDate(filepath.Join(dir, "IMG_0001.HEIC")); ok {
		t.Errorf("dated %v, want none", when)
	}
}

// A JPEG saved under a .heic name keeps its EXIF where a JPEG keeps it.
func TestAJPEGNamedHEICIsStillDated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "IMG_0002.heic", exifPhoto("2024:07:22 08:14:30", "a jpeg"))
	when, source, ok := cameraDate(filepath.Join(dir, "IMG_0002.heic"))
	if !ok || source != FromEXIF || when.Year() != 2024 {
		t.Errorf("got %v %q %v, want 2024 from its EXIF", when, source, ok)
	}
}

// A video that came through a chat was made again on the way: its date is
// when it was received.
func TestAChatVideoWasReceived(t *testing.T) {
	t.Parallel()
	c := Capture{When: time.Now(), Source: FromVideo, Origin: OriginOf("", "VID-20190714-WA0001.mp4")}
	if got := c.Kind(); got != DateReceived {
		t.Errorf("kind %q, want %q", got, DateReceived)
	}
}

// Google's date is an instant: a photo taken travelling keeps the hour and
// the day the camera had there. A date corrected in Google stands.
func TestAPhotoTakenElsewhereKeepsTheCamerasClock(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("no timezone database")
	}
	was := time.Local
	time.Local = rome
	t.Cleanup(func() { time.Local = was })
	dir := t.TempDir()
	for _, c := range []struct {
		name, camera, google string
		source               DateSource
	}{
		{"MVIMG_20181117_204031.jpg", "2018:11:17 20:40:31", "2018:11:18 02:40:31", FromEXIF},                           // New York
		{"00100dPORTRAIT_00100_BURST20190615155046958_COV.jpg", "2019:06:15 15:50:46", "2019:06:15 14:50:46", FromEXIF}, // Greece
		{"IMG_20100829_095919.jpg", "2010:08:29 09:59:19", "2010:08:29 11:59:19", FromEXIF},                             // Google read it as UTC
		{"nepal.jpg", "2019:06:15 18:35:46", "2019:06:15 14:50:46", FromEXIF},
		{"home.jpg", "2019:06:15 15:50:46", "2019:06:15 15:50:46", FromSidecar},
		{"DSCF5827.JPG", "2020:08:08 19:48:17", "2020:08:08 07:48:00", FromSidecar}, // corrected by a person
		{"IMG_20181113_072400-COLLAGE.jpg", "2018:11:13 07:24:00", "2018:11:13 07:52:23", FromSidecar},
		{"days.jpg", "2019:06:15 15:50:46", "2019:06:14 15:50:46", FromSidecar},
		{"none.jpg", "", "2019:06:14 15:50:46", FromSidecar},
		{"20181117_204031.mp4", "2018:11:17 20:40:31", "2018:11:18 02:40:31", FromSidecar}, // a video has no clock
	} {
		google, err := time.ParseInLocation("2006:01:02 15:04:05", c.google, rome)
		if err != nil {
			t.Fatal(err)
		}
		write(t, dir, c.name, exifPhoto(c.camera, c.name))
		sidecar(t, dir, c.name, google.Unix())
		got := DateOf(filepath.Join(dir, c.name), "", filepath.Join(dir, c.name+".supplemental-metadata.json"))
		want := c.google
		if c.source == FromEXIF {
			want = c.camera
		}
		if at := got.Local(rome).Format("2006:01:02 15:04:05"); got.Source != c.source || at != want {
			t.Errorf("%s: %s %s, want %s %s", c.name, at, got.Source, want, c.source)
		}
	}
}

// A Live Photo is one picture in two files: its video has the photo's clock.
// A clip that only shares the photo's name keeps the date it had.
func TestALivePhotosVideoHasItsPhotosDate(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("no timezone database")
	}
	was := time.Local
	time.Local = rome
	t.Cleanup(func() { time.Local = was })
	dir := t.TempDir()
	google := time.Date(2018, 11, 18, 2, 40, 31, 0, rome)
	for name, camera := range map[string]string{"TRIP": "2018:11:17 20:40:31", "HOME": "2018:11:18 02:40:31", "CLIP": "2018:11:17 20:40:31", "ZERO": "2018:11:17 20:40:31", "IPHONE": "2018:11:17 20:40:31"} {
		path := "Photos from 2018/" + name
		write(t, dir, path+".jpg", exifPhoto(camera, name))
		sidecar(t, dir, path+".jpg", google.Unix())
	}
	write(t, dir, "Photos from 2018/TRIP.mp4", movie(google.Add(2*time.Second)))
	write(t, dir, "Photos from 2018/HOME.mp4", movie(google.Add(3*time.Second)))
	write(t, dir, "Photos from 2018/CLIP.mp4", movie(google.Add(5*time.Minute)))
	write(t, dir, "Photos from 2018/ZERO.mp4", movie(time.Time{}))
	// An iPhone's, with its own clock in New York.
	write(t, dir, "Photos from 2018/IPHONE.MOV", iPhoneMovie(google.Add(2*time.Second), "2018-11-17T20:40:31-0500"))
	// The photo's sidecar has another extension in its title.
	write(t, dir, "Photos from 2018/HEIC.heic", exifPhoto("2018:11:17 20:40:31", "HEIC"))
	write(t, dir, "Photos from 2018/HEIC.json", []byte(fmt.Sprintf(`{"title":"HEIC.JPG","photoTakenTime":{"timestamp":"%d"}}`, google.Unix())))
	write(t, dir, "Photos from 2018/HEIC.mp4", movie(google.Add(2*time.Second)))
	// A numbered copy whose sidecar is another photo's does not pass it on.
	long := "IMG_" + strings.Repeat("a", 42)
	other := time.Date(2016, 1, 1, 10, 0, 0, 0, rome)
	write(t, dir, "Photos from 2018/"+long+".jpg", exifPhoto("2016:01:01 10:00:00", "long"))
	write(t, dir, "Photos from 2018/"+long+"(1).jpg", exifPhoto("2018:11:17 20:40:31", "long1"))
	write(t, dir, "Photos from 2018/"+long+".json", []byte(fmt.Sprintf(`{"title":"%s.jpg","photoTakenTime":{"timestamp":"%d"}}`, long, other.Unix())))
	write(t, dir, "Photos from 2018/"+long+"(1).mp4", movie(google.Add(2*time.Second)))
	items, err := ReadTakeout(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		long + "(1).mp4": "2018-11-18 02:40:33 video false",
		"HEIC.mp4":       "2018-11-17 20:40:31 exif false",
		"TRIP.mp4":       "2018-11-17 20:40:31 exif false",
		"IPHONE.MOV":     "2018-11-17 20:40:31 exif false",
		"HOME.mp4":       "2018-11-18 02:40:31 sidecar false",
		"CLIP.mp4":       "2018-11-18 02:40:31 sidecar true",
		"ZERO.mp4":       "2018-11-18 02:40:31 sidecar true",
	}
	for _, item := range items {
		name := filepath.Base(item.Path)
		c := item.Capture
		got := fmt.Sprintf("%s %s %t", c.Local(rome).Format("2006-01-02 15:04:05"), c.Source, item.Shared)
		if want[name] != "" && got != want[name] {
			t.Errorf("%s: %s, want %s", name, got, want[name])
		}
		delete(want, name)
	}
	if len(want) > 0 {
		t.Errorf("not read: %v", want)
	}
}

// Every kind of file the library takes has a type to be sent as.
func TestEveryKindOfFileHasAType(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"A.JPG": "image/jpeg", "a.heic": "image/heic", "a.Dng": "image/x-adobe-dng", "a.MOV": "video/quicktime", "a.txt": "application/octet-stream", "a": "application/octet-stream"} {
		if got := TypeOf(name); got != want || IsMedia(name) != (got != "application/octet-stream") {
			t.Errorf("%s is %s, want %s", name, got, want)
		}
	}
	for ext, kind := range photoTypes {
		// A camera's raw type is image/x-, and one of the raw files developed.
		if !strings.HasPrefix(kind, "image/") || IsVideo("a"+ext) || strings.HasPrefix(kind, "image/x-") != raw.Is("a"+ext) {
			t.Errorf("%s is %s", ext, kind)
		}
	}
	for ext, kind := range videoTypes {
		if !strings.HasPrefix(kind, "video/") || !IsVideo("a"+ext) {
			t.Errorf("%s is %s", ext, kind)
		}
	}
}
