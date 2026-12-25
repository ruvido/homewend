// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"iter"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/abema/go-mp4"
	"github.com/gen2brain/heic"
)

// DateSource says where a capture date came from. The user is shown it, because
// "we think this is from 2019" and "Google says this is from 2019" are different
// claims and only one of them is ours.
type DateSource string

const (
	FromSidecar DateSource = "sidecar" // Google's own answer
	FromEXIF    DateSource = "exif"    // the camera's answer: its clock, with no zone
	FromVideo   DateSource = "video"   // a video's header, read as the camera's clock
	FromGiven   DateSource = "given"   // the person's answer, given before an import: a clock, like the camera's
	FromFolder  DateSource = "folder"  // the year Takeout filed it under
	FromName    DateSource = "name"    // the day and time in the file's name: a guess, the file says nothing
	FromNameDay DateSource = "nameday" // only the day in the file's name, as WhatsApp writes it
	FromApp     DateSource = "app"     // the date another photo app kept, for a file whose camera wrote none: a guess
	// What a photo with no date of its own took at its import, as chosen
	// for its folder (GroupDating).
	FromSaved      DateSource = "saved"      // when its file was last written
	FromFolderDay  DateSource = "folderday"  // the day in its folder's name
	FromFolderYear DateSource = "folderyear" // the year its folder is named for
	LeftUndated    DateSource = "undated"    // none, and none is to be looked for in its name
	NoDate         DateSource = "none"       // and we do not invent one
)

// Guessed is how much of a date this source guesses: "year" (Google's
// folder), "day" or "time" (a file's name, another app's record); "" when
// it is not a guess.
func (s DateSource) Guessed() string {
	switch s {
	case yearSources[0], yearSources[1]:
		return "year"
	case FromNameDay, FromFolderDay:
		return "day"
	case FromName, FromApp, FromSaved:
		return "time"
	}
	return ""
}

// yearSources are the sources that know a photo's year alone.
var yearSources = [...]DateSource{FromFolder, FromFolderYear}

// certain is whether s is no guess: the camera's word, a sidecar's, the person's.
func (s DateSource) certain() bool { return !s.Undated() && s.Guessed() == "" }

// Undated is whether s says no date at all.
func (s DateSource) Undated() bool { return s == NoDate || s == LeftUndated || s == "" }

// yearOnly is whether a date from s says the year only: a year's
// folder, neither a day nor a month (folderOf).
func (s DateSource) yearOnly() bool { return s.Guessed() == "year" }

// monthOf is the month a date from s is filed in, t's own; none for a
// date of the year only.
func monthOf(s DateSource, t time.Time) int {
	if s.yearOnly() {
		return 0
	}
	return int(t.Month())
}

// Capture is when a photo was taken, how we know, and what made it.
type Capture struct {
	When   time.Time
	Source DateSource
	Origin Origin
	// clock: When is already a clock, as the catalog keeps every date; a
	// date read back from it is not moved again.
	clock bool
}

// Local is the capture's time on the clock it is filed by, in loc. Google's
// sidecar is an instant, moved into loc, as another app's date with no zone. A camera's clock — a photo's EXIF,
// a video's header as read — is already the clock of where it was taken,
// with no zone to move from: it is kept, or a photo of 23:30 on New Year's
// Eve in Rome, read as UTC and moved, lands in the next year. A folder's
// year has no clock at all.
func (c Capture) Local(loc *time.Location) time.Time {
	if (c.Source == FromSidecar || c.Source == FromApp) && !c.clock {
		return asClock(c.When.In(loc))
	}
	return c.When
}

// asClock is t's wall-clock time held in a UTC time: how the catalog keeps a
// date, and how the grid, its counts and the folders read it.
func asClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

// DateOf answers "when was this taken?" in the order of how much the answer can
// be trusted, and stops at the first real one.
//
// **The file's modification time is never consulted, and that is deliberate.**
// Takeout sets it to the moment it built the archive — every file in the export
// we downloaded carries 24 September 2026 — so a program that trusts mtime files
// a whole life of photographs under the day it downloaded them. It is the most
// obvious source and the only one that is certainly wrong.
func DateOf(mediaPath, folder, sidecar string) Capture {
	var note sidecarNote
	if sidecar != "" {
		// One that cannot be read says nothing; the file still may.
		note, _ = readSidecar(sidecar)
	}
	name := filepath.Base(mediaPath)
	origin := OriginOf(note.AppSource.AndroidPackageName, name)
	if taken, ok := note.taken(); ok {
		google := asClock(taken.In(time.Local))
		if when, source, ok := uploadedLate(name, google); ok {
			return Capture{When: when, Source: source, Origin: origin}
		}
		if when, ok := elsewhere(mediaPath, google); ok {
			return Capture{When: when, Source: FromEXIF, Origin: origin}
		}
		return Capture{When: taken, Source: FromSidecar, Origin: origin}
	}
	if when, source, ok := cameraDate(mediaPath); ok {
		return Capture{When: when, Source: source, Origin: origin}
	}
	// "Photos from 2019" is not a date, but it is Google's own filing and it is
	// better than nothing: the photo lands in the right year, in a month folder
	// that says it is unknown.
	capture := Capture{Source: NoDate, Origin: origin}
	if match := yearFolder.FindStringSubmatch(folder); match != nil {
		if year, err := strconv.Atoi(match[1]); err == nil {
			capture.When, capture.Source = time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), FromFolder
		}
	}
	capture, _ = dateNamed(capture, name)
	return capture
}

// ofLivePhoto is a video's date when it is part of the Live Photo still: the
// camera's clock there too, or the two would be hours apart. Its header must
// say the same minute as Google's date, the still's: 1,483 of 1,500 in a real
// export, and the 17 others were a zone off. Any other video keeps its own.
func ofLivePhoto(c Capture, path, still string) (Capture, bool) {
	if still == "" || IsVideo(still) || c.Source != FromSidecar {
		return c, false
	}
	google := c.Local(time.Local)
	// The header, which the measure was taken on: an iPhone's own clock,
	// taken abroad, is hours off Google's on this computer.
	ended, ok := headerDate(path)
	if !ok || ended.Sub(google).Abs() > time.Minute {
		return c, false
	}
	if when, ok := elsewhere(still, google); ok {
		c.When, c.Source = when, FromEXIF
	}
	return c, true
}

// uploadedLate is the date in a WhatsApp file's name, when Google's is more
// than a day after it, or in a screenshot's, when it is more than a minute.
// WhatsApp leaves no date inside, so Google has the day
// of the upload: in a real export 3,765 of 10,498, most of them months late.
// The name is the day the file came through the chat, and no picture is
// taken after it was sent: a date a person corrected is an earlier one, which
// stands. Signal's names say the same, but 2 late files are too few to rule on.
// A screenshot's name has the second it was taken: of 171 in a real export
// Google's is later by over six minutes in 34, and earlier in none.
func uploadedLate(name string, google time.Time) (time.Time, DateSource, bool) {
	when, source, ok := nameDate(name)
	day := func(t time.Time) time.Time { return t.Truncate(24 * time.Hour) }
	late := false
	switch OriginOf("", name) {
	case OriginWhatsApp:
		late = day(google).Sub(day(when)) > 24*time.Hour
	case OriginScreenshot:
		late = google.Sub(when) > time.Minute
	}
	return when, source, ok && late
}

// elsewhere is the camera's clock in a photo, when it and Google's, on this
// computer's, are a time zone apart: taken travelling, 20:40 in New York is
// not 02:40 of the next day. Google has the camera's clock moved by a zone,
// so the two are whole quarters of an hour apart, to the second: 622 photos
// of a real export are, and the 18 that are seconds off were dated by a
// person in Google, or are collages it made. More than 14 hours is no zone.
// A video's header has no clock of its own place, and says nothing here.
func elsewhere(path string, google time.Time) (time.Time, bool) {
	if IsVideo(path) {
		return time.Time{}, false
	}
	when, _, ok := cameraDate(path)
	apart := when.Sub(google)
	return when, ok && apart != 0 && apart.Abs() <= 14*time.Hour && apart%(15*time.Minute) == 0
}

// dateNamed is c with the date name says, when c has none or only Google's
// year. The name stands against that year: in a real export all 44 that
// disagreed were WhatsApp files Google had filed under the year of their
// upload, and its year is UTC's, another one on New Year's night.
func dateNamed(c Capture, name string) (Capture, bool) {
	if c.Source != NoDate && c.Source != FromFolder {
		return c, false
	}
	when, source, ok := nameDate(name)
	if !ok {
		return c, false
	}
	c.When, c.Source = when, source
	return c, true
}

// cameraDate is when the camera says the photo or video was taken, and
// which kind of answer that is: the EXIF of a JPEG, a TIFF or a HEIC, the
// header of an MP4 or a MOV. A card or a folder has no sidecar, so this is
// all a file brought from one can say.
func cameraDate(path string) (time.Time, DateSource, bool) {
	if IsVideo(path) {
		when, ok := videoDate(path)
		return when, FromVideo, ok
	}
	if IsHEIC(path) {
		if when, ok := heicDate(path); ok {
			return when, FromEXIF, true
		}
		// A JPEG saved with the wrong name still has its EXIF where a JPEG
		// keeps it.
	}
	when, ok := exifDate(path)
	return when, FromEXIF, ok
}

// heicDate reads DateTimeOriginal out of a HEIC. Its EXIF is an item the meta
// box points at, not a block near the start as in a JPEG: the decoder the
// thumbnails use already finds it.
func heicDate(path string) (when time.Time, ok bool) {
	exif := heicExif(path)
	if exif == nil {
		return time.Time{}, false
	}
	return cameraClock(exif.DateTimeOriginal)
}

// heicExif is the EXIF of the HEIC at path, or nil.
func heicExif(path string) (exif *heic.Exif) {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	// The decoder trusts the sizes a file declares: a damaged one can make it
	// panic (measured 09/11, a meta box claiming more than the file holds).
	// One damaged photo on a card has no date; it does not stop the rest.
	defer func() {
		if recover() != nil {
			exif = nil
		}
	}()
	if exif, err = heic.DecodeExif(file); err != nil {
		return nil
	}
	return exif
}

// IsHEIC says whether the photo at path is a HEIC, by its name.
func IsHEIC(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".heic" || ext == ".heif"
}

// videoDate reads the creation time in an MP4's or a MOV's movie header. It
// is UTC, as the format says, and many write it so: measured 09/11 on a
// Samsung phone (11:57:38 for a file it named 125635, in Rome at +01:00) and
// a Fujifilm X-T3 (17:23:15 against its EXIF's 18:22:47 at +01:00). It is
// when the recording ended, not when it began: seconds later, the same day.
//
// It is returned as a camera's clock, like a photo's EXIF: the instant on
// this computer's clock, which is the zone a library is filed in by default
// (Options.Location). A video and the photos of the same minute then sort
// together, and the grid, which shows a camera's clock, shows its hour.
//
// An iPhone also writes the camera's own clock, with its zone, in the
// metadata key com.apple.quicktime.creationdate (Apple, "QuickTime Metadata
// Keys"); when there is one it is the date. Taken abroad, the header moved
// to this computer's zone is hours off the photo's EXIF, and a Live Photo's
// two files would land apart.
//
// Other cameras write their own clock in the header too, an hour or two late
// when read as UTC: measured 24/12 against the photos numbered around them
// on 148 films of a Fujifilm X100 and an X-T1, and 39 of a Canon EOS 5D Mark
// II. A Fujifilm says the clock again as its photos do (makerClock).
func videoDate(path string) (time.Time, bool) {
	if created, ok := movieClock(path); ok {
		return asClock(created), true
	}
	when, own, ok := makerClock(path)
	if ok {
		return when, true
	}
	if own {
		// The digits as written.
		return headerTime(path)
	}
	return headerDate(path)
}

// headerDate is videoDate by the movie header alone.
func headerDate(path string) (time.Time, bool) {
	when, ok := headerTime(path)
	return asClock(when.In(time.Local)), ok
}

// headerTime is the creation time in the movie header, as UTC.
func headerTime(path string) (time.Time, bool) {
	mvhd := movieHeader(path)
	if mvhd == nil {
		return time.Time{}, false
	}
	seconds := uint64(mvhd.CreationTimeV0)
	if mvhd.GetVersion() == 1 {
		seconds = mvhd.CreationTimeV1
	}
	// Zero is a camera that wrote no date: 1 January 1904, not a day anyone
	// filmed.
	if seconds == 0 {
		return time.Time{}, false
	}
	when := time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(seconds) * time.Second)
	if when.Year() < 1970 {
		return time.Time{}, false
	}
	return when, true
}

// movieHeader is an MP4's or a MOV's movie header, nil for any other file.
func movieHeader(path string) *mp4.Mvhd {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	boxes, err := mp4.ExtractBoxWithPayload(file, nil, mp4.BoxPath{mp4.BoxTypeMoov(), mp4.BoxTypeMvhd()})
	if err != nil || len(boxes) == 0 {
		return nil
	}
	mvhd, _ := boxes[0].Payload.(*mp4.Mvhd)
	return mvhd
}

// exifClock is a date as EXIF writes it.
var exifClock = regexp.MustCompile(`\d{4}:\d\d:\d\d \d\d:\d\d:\d\d\x00`)

// makerClock is what the box a camera's maker adds to a movie (udta) says of
// its clock: when it was filmed, in a Fujifilm's EXIF; or that the movie
// header is on the camera's own clock, a Canon of those measured (videoDate).
func makerClock(path string) (when time.Time, own, ok bool) {
	file, err := os.Open(path)
	if err != nil {
		return time.Time{}, false, false
	}
	defer file.Close()
	udta := mp4.BoxPath{mp4.BoxTypeMoov(), mp4.BoxTypeUdta()}
	fujifilm, canon := mp4.StrToBoxType("MVTG"), mp4.StrToBoxType("CNMN")
	boxes, err := mp4.ExtractBoxes(file, nil, []mp4.BoxPath{{udta[0], udta[1], fujifilm}, {udta[0], udta[1], canon}})
	if err != nil {
		return time.Time{}, false, false
	}
	for _, b := range boxes {
		if _, err := b.SeekToPayload(file); err != nil {
			return time.Time{}, false, false
		}
		// The dates come before the maker's own notes, of 10 KB and more.
		said, err := io.ReadAll(io.LimitReader(file, int64(min(b.Size-b.HeaderSize, 4096))))
		if err != nil {
			return time.Time{}, false, false
		}
		if b.Type == canon {
			own = strings.TrimRight(string(said), "\x00") == "Canon EOS 5D Mark II"
		} else if when, ok = cameraClock(string(exifClock.Find(said))); ok {
			return when, true, true
		}
	}
	return time.Time{}, own, false
}

// creationKey is the metadata key of the camera's clock in an iPhone's MOV.
const creationKey = "com.apple.quicktime.creationdate"

// movieClock is the camera's clock a movie keeps under creationKey, with
// its zone. A metadata box that does not read is none: the header still
// dates the video.
func movieClock(path string) (time.Time, bool) {
	file, err := os.Open(path)
	if err != nil {
		return time.Time{}, false
	}
	defer file.Close()
	meta := mp4.BoxPath{mp4.BoxTypeMoov(), mp4.BoxTypeMeta()}
	boxes, err := mp4.ExtractBoxes(file, nil, []mp4.BoxPath{
		append(meta, mp4.BoxTypeKeys()),
		append(meta, mp4.BoxTypeIlst(), mp4.BoxTypeAny()),
	})
	if err != nil {
		return time.Time{}, false
	}
	at := 0
	items := map[int][]byte{}
	for _, b := range boxes {
		// Each box is read with its own context, not as
		// ExtractBoxesWithPayload does, with none: a numbered item is one
		// only under an ilst whose keys were counted (go-mp4 v1.7.4).
		if _, err := b.SeekToPayload(file); err != nil {
			return time.Time{}, false
		}
		payload, _, err := mp4.UnmarshalAny(file, b.Type, b.Size-b.HeaderSize, b.Context)
		if err != nil {
			continue
		}
		switch p := payload.(type) {
		case *mp4.Keys:
			for i, k := range p.Entries {
				if string(k.KeyValue) == creationKey {
					at = i + 1
				}
			}
		case *mp4.Item:
			// A numbered item's box type is its key's index, from 1.
			items[int(binary.BigEndian.Uint32(b.Type[:]))] = p.Data.Data
		}
	}
	if at == 0 {
		return time.Time{}, false
	}
	// ISO 8601, with or without the colon in the zone.
	for _, layout := range []string{"2006-01-02T15:04:05-0700", time.RFC3339} {
		if created, err := time.Parse(layout, string(items[at])); err == nil && created.Year() >= 1970 {
			return created, true
		}
	}
	return time.Time{}, false
}

// VideoLength is how long an MP4 or a MOV says it lasts, 0 when it does not.
func VideoLength(path string) time.Duration {
	mvhd := movieHeader(path)
	if mvhd == nil || mvhd.Timescale == 0 {
		return 0
	}
	length, unknown := uint64(mvhd.DurationV0), uint64(math.MaxUint32)
	if mvhd.GetVersion() == 1 {
		length, unknown = mvhd.DurationV1, math.MaxUint64
	}
	seconds := float64(length) / float64(mvhd.Timescale)
	// All ones is a length not known (ISO/IEC 14496-12, 8.2.2); more than a
	// Duration holds is no video's.
	if length == unknown || seconds > time.Duration(math.MaxInt64).Seconds()/2 {
		return 0
	}
	return time.Duration(seconds * float64(time.Second))
}

// exifDate reads DateTimeOriginal out of a JPEG or TIFF, and nothing else.
//
// Deliberately minimal: one tag, read-only, no dependency. We never write a
// byte of metadata — that is a product decision as much as an engineering one —
// so a full EXIF library would be a large surface for a single number.
func exifDate(path string) (time.Time, bool) {
	file, err := os.Open(path)
	if err != nil {
		return time.Time{}, false
	}
	defer file.Close()

	// The APP1 segment lives near the front, and is 64 KB at most: the
	// first 128 KB hold it, a JPEG of a camera being little more than a
	// megabyte. Only a file it is not found in is read on, up to a
	// megabyte, far more than enough.
	head := make([]byte, 1<<20)
	n, err := io.ReadFull(file, head[:128<<10])
	if err != nil && n == 0 {
		return time.Time{}, false
	}
	if raw, ok := dateIn(head[:n]); ok {
		return cameraClock(raw)
	}
	if n < 128<<10 {
		return time.Time{}, false
	}
	if head := tiffHead(file, head[:n]); head != nil {
		raw, _ := dateIn(head)
		return cameraClock(raw)
	}
	more, _ := io.ReadFull(file, head[n:])
	raw, ok := dateIn(head[:n+more])
	if !ok {
		return time.Time{}, false
	}
	return cameraClock(raw)
}

// tiffHead is a TIFF of the directories of the TIFF r alone, without its
// pixels, when they are not all in head, its start: an editor writes them
// after the pixels, tens of megabytes on. Nil when r is no such file, or its
// directories cannot be read.
func tiffHead(r io.ReaderAt, head []byte) []byte {
	if len(head) < 8 {
		return nil
	}
	tiff, order, ok := exifHeader(head)
	if !ok || tiff != 0 || order.Uint16(head[2:4]) != 42 {
		return nil
	}
	if ifd0 := int(order.Uint32(head[4:8])); ifd0 <= len(head)-2 && subIFD(head, 0, ifd0, order) <= len(head)-2 {
		return nil
	}
	out := slices.Clone(head[:8])
	// Each directory copied to the end of out, what its entries point at
	// after it, and their offsets written anew.
	var copyIFD func(at int64, depth int) (int, bool)
	copyIFD = func(at int64, depth int) (int, bool) {
		var b [2]byte
		// A damaged file may point at directories without end.
		if len(out) > 1<<20 {
			return 0, false
		}
		if _, err := r.ReadAt(b[:], at); err != nil {
			return 0, false
		}
		entries := make([]byte, 12*int(order.Uint16(b[:])))
		if _, err := r.ReadAt(entries, at+2); err != nil {
			return 0, false
		}
		start := len(out)
		out = append(append(append(out, b[:]...), entries...), 0, 0, 0, 0) // no next directory
		for i := 0; i < len(entries); i += 12 {
			e := entries[i : i+12]
			tag, kind, count, value := order.Uint16(e), order.Uint16(e[2:]), order.Uint32(e[4:]), order.Uint32(e[8:])
			set := func(v int) { order.PutUint32(out[start+2+i+8:], uint32(v)) }
			if tag == tagExifIFD || tag == tagInteropIFD {
				sub, ok := 0, false
				if depth < 2 {
					sub, ok = copyIFD(int64(value), depth+1)
				}
				if !ok {
					sub = 0
				}
				set(sub)
				continue
			}
			// The texts, the dates and the camera, and the rationals, how it
			// was taken. The rest is the pixels' own.
			size := int(count)
			if kind == 5 || kind == 10 {
				size *= 8
			}
			if (kind != 2 || count <= 4) && kind != 5 && kind != 10 || count > 1<<10 {
				continue
			}
			text := make([]byte, size)
			if _, err := r.ReadAt(text, int64(value)); err != nil {
				continue
			}
			set(len(out))
			out = append(out, text...)
		}
		return start, true
	}
	first, ok := copyIFD(int64(order.Uint32(head[4:8])), 0)
	if !ok {
		return nil
	}
	order.PutUint32(out[4:8], uint32(first))
	return out
}

// dateIn is the DateTimeOriginal of the EXIF in head, a file's start.
func dateIn(head []byte) (string, bool) {
	offset, order, ok := exifHeader(head)
	if !ok {
		return "", false
	}
	return findDateTimeOriginal(head, offset, order)
}

// cameraClock reads EXIF's "2019:07:14 18:22:05". It has no zone: the
// wall-clock time is all there is, kept in a UTC time and never moved (see
// Capture.Local).
func cameraClock(raw string) (time.Time, bool) {
	when, err := time.Parse("2006:01:02 15:04:05", strings.TrimRight(raw, "\x00 "))
	if err != nil || when.Year() < 1900 {
		return time.Time{}, false
	}
	return when, true
}

// exifHeader finds the TIFF header inside a JPEG's APP1 segment, or at the very
// start for a bare TIFF, and returns where it begins and its byte order.
func exifHeader(data []byte) (int, binary.ByteOrder, bool) {
	if len(data) > 4 {
		switch {
		case data[0] == 'I' && data[1] == 'I':
			return 0, binary.LittleEndian, true
		case data[0] == 'M' && data[1] == 'M':
			return 0, binary.BigEndian, true
		}
	}
	at := bytes.Index(data, []byte("Exif\x00\x00"))
	if at < 0 || at+6+4 > len(data) {
		return 0, nil, false
	}
	tiff := at + 6
	switch {
	case data[tiff] == 'I' && data[tiff+1] == 'I':
		return tiff, binary.LittleEndian, true
	case data[tiff] == 'M' && data[tiff+1] == 'M':
		return tiff, binary.BigEndian, true
	}
	return 0, nil, false
}

const (
	tagDateTimeOriginal = 0x9003
	tagExifIFD          = 0x8769
	tagInteropIFD       = 0xa005
)

func findDateTimeOriginal(data []byte, tiff int, order binary.ByteOrder) (string, bool) {
	if tiff+8 > len(data) {
		return "", false
	}
	first := int(order.Uint32(data[tiff+4 : tiff+8]))

	// The tag lives in the Exif sub-IFD, which the main one points at. Both are
	// walked because some writers put it in either.
	for _, ifd := range []int{first, subIFD(data, tiff, first, order)} {
		if ifd <= 0 {
			continue
		}
		if value, ok := readTag(data, tiff, ifd, tagDateTimeOriginal, order); ok {
			return value, true
		}
	}
	return "", false
}

func subIFD(data []byte, tiff, ifd int, order binary.ByteOrder) int {
	value, ok := readTagOffset(data, tiff, ifd, tagExifIFD, order)
	if !ok {
		return 0
	}
	return value
}

func eachEntry(data []byte, tiff, ifd int, order binary.ByteOrder, visit func(tag uint16, kind uint16, count uint32, at int) bool) {
	start := tiff + ifd
	if start < 0 || start > len(data)-2 {
		return
	}
	count := int(order.Uint16(data[start : start+2]))
	for i := 0; i < count; i++ {
		at := start + 2 + i*12
		if at+12 > len(data) {
			return
		}
		if visit(order.Uint16(data[at:at+2]), order.Uint16(data[at+2:at+4]),
			order.Uint32(data[at+4:at+8]), at) {
			return
		}
	}
}

func readTag(data []byte, tiff, ifd int, want uint16, order binary.ByteOrder) (string, bool) {
	var found string
	var ok bool
	eachEntry(data, tiff, ifd, order, func(tag, kind uint16, count uint32, at int) bool {
		if tag != want || kind != 2 || count == 0 { // 2 = ASCII
			return false
		}
		// Four bytes or fewer are in the entry itself.
		valueAt := at + 8
		if count > 4 {
			valueAt = tiff + int(order.Uint32(data[at+8:at+12]))
		}
		end := valueAt + int(count)
		if valueAt < 0 || end < valueAt || end > len(data) {
			return true
		}
		found, ok = string(data[valueAt:end]), true
		return true
	})
	return found, ok
}

func readTagOffset(data []byte, tiff, ifd int, want uint16, order binary.ByteOrder) (int, bool) {
	var found int
	var ok bool
	eachEntry(data, tiff, ifd, order, func(tag, kind uint16, count uint32, at int) bool {
		if tag != want {
			return false
		}
		found, ok = int(order.Uint32(data[at+8:at+12])), true
		return true
	})
	return found, ok
}

// readShort is a tag's whole number: a SHORT, or a LONG some writers give
// it, both held in the entry itself.
func readShort(data []byte, tiff, ifd int, want uint16, order binary.ByteOrder) (int, bool) {
	var found int
	var ok bool
	eachEntry(data, tiff, ifd, order, func(tag, kind uint16, count uint32, at int) bool {
		if tag != want || (kind != 3 && kind != 4) { // 3 = SHORT, 4 = LONG
			return false
		}
		if kind == 3 {
			found = int(order.Uint16(data[at+8 : at+10]))
		} else {
			found = int(order.Uint32(data[at+8 : at+12]))
		}
		ok = true
		return true
	})
	return found, ok
}

const tagOrientation = 0x0112

// exifHead is the beginning of the file at path, with its EXIF: the segment
// is 64 KB at most, after the few bytes before it.
func exifHead(path string) (head []byte, tiff int, order binary.ByteOrder, ok bool) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, nil, false
	}
	defer file.Close()
	head = make([]byte, 1<<17)
	n, _ := io.ReadFull(file, head)
	head = head[:n]
	if n == cap(head) {
		if whole := tiffHead(file, head); whole != nil {
			head = whole
		}
	}
	tiff, order, ok = exifHeader(head)
	return head, tiff, order, ok && tiff+8 <= len(head)
}

// EmbeddedThumbnails are the small JPEGs a camera writes in the photo at
// path, beside the photo itself: in the EXIF, and in a FlashPix stream, each
// nil when there is none.
func EmbeddedThumbnails(path string) (exif, flashPix []byte) {
	return exifThumbnail(path), flashPixThumbnail(path)
}

// flashPixThumbnail is the JPEG in a FlashPix stream of a photo's APP2
// segments (the EXIF standard, "FPXR"): after the name and a version byte,
// 2 says a piece of a stream, then its number, its offset and the piece. One
// with a piece missing or out of its place is left. A Fuji's is 320 by 240,
// where its EXIF's is 160 by 120.
func flashPixThumbnail(path string) []byte {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	// A camera's is some 20 KB: what asks for more is no thumbnail.
	const most = 1 << 20
	read := 0
	streams := map[uint16][]byte{}
	for data := range APP2(file) {
		if len(data) > 13 && string(data[:5]) == "FPXR\x00" && data[6] == 2 {
			n, at := binary.BigEndian.Uint16(data[7:]), binary.BigEndian.Uint32(data[9:])
			if read += len(data); read > most || int(at) != len(streams[n]) {
				return nil
			}
			streams[n] = append(streams[n], data[13:]...)
		}
	}
	var largest []byte
	for _, data := range streams {
		if at := bytes.Index(data, []byte{0xff, 0xd8, 0xff}); at >= 0 && len(data)-at > len(largest) {
			largest = data[at:]
		}
	}
	return largest
}

// APP2 are the APP2 segments of the JPEG r, among those before its picture:
// where a FlashPix stream and a colour profile are.
func APP2(r io.Reader) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		in := bufio.NewReader(r)
		var b [4]byte
		if _, err := io.ReadFull(in, b[:2]); err != nil || b[0] != 0xff || b[1] != 0xd8 {
			return
		}
		for {
			if _, err := io.ReadFull(in, b[:]); err != nil || b[0] != 0xff || (b[1] < 0xe0 || b[1] > 0xef) && b[1] != 0xfe {
				return // past the APP segments and the comments
			}
			size := int(binary.BigEndian.Uint16(b[2:])) - 2
			if size < 0 {
				return
			}
			if b[1] != 0xe2 {
				if _, err := in.Discard(size); err != nil {
					return
				}
				continue
			}
			data := make([]byte, size)
			if _, err := io.ReadFull(in, data); err != nil || !yield(data) {
				return
			}
		}
	}
}

// exifThumbnail is the JPEG in IFD1, where tags 0x0201 and 0x0202 say where
// it begins and how long it is (the EXIF standard, JPEGInterchangeFormat).
func exifThumbnail(path string) []byte {
	head, tiff, order, ok := exifHead(path)
	if !ok {
		return nil
	}
	ifd0 := tiff + int(order.Uint32(head[tiff+4:tiff+8]))
	if ifd0 < tiff || ifd0 > len(head)-2 {
		return nil
	}
	next := ifd0 + 2 + 12*int(order.Uint16(head[ifd0:ifd0+2]))
	if next > len(head)-4 {
		return nil
	}
	ifd1 := int(order.Uint32(head[next : next+4]))
	begins, ok1 := readTagOffset(head, tiff, ifd1, 0x0201, order)
	size, ok2 := readTagOffset(head, tiff, ifd1, 0x0202, order)
	at := tiff + begins
	if ifd1 == 0 || !ok1 || !ok2 || at <= tiff || size <= 0 || size > len(head) || at > len(head)-size {
		return nil
	}
	return head[at : at+size]
}

// Shot is how a photo was taken, as its EXIF says: each 0 when it does not
// say.
type Shot struct {
	FNumber float64 `json:"fnumber,omitempty"`
	// Exposure in seconds, 0.004 for 1/250.
	Exposure float64 `json:"exposure,omitempty"`
	ISO      int     `json:"iso,omitempty"`
	// Focal length in millimetres.
	Focal float64 `json:"focal,omitempty"`
}

// The tags of Shot, in the Exif directory.
const (
	tagExposureTime = 0x829a
	tagFNumber      = 0x829d
	tagISO          = 0x8827
	tagFocalLength  = 0x920a
)

// CameraOf is the camera that took the photo at path, "FUJIFILM X-T3": the
// make and the model its EXIF names, the make once, "" when it does not say;
// and how it was taken. Its EXIF is read once.
func CameraOf(path string) (string, Shot) {
	var maker, model string
	var shot Shot
	var exif *heic.Exif
	if IsHEIC(path) {
		exif = heicExif(path)
	}
	if exif != nil {
		maker, model = exif.Make, exif.Model
		shot = Shot{FNumber: exif.FNumber, Exposure: exif.ExposureTime, ISO: exif.ISOSpeed, Focal: exif.FocalLength}
	} else if head, tiff, order, ok := exifHead(path); ok {
		ifd0 := int(order.Uint32(head[tiff+4 : tiff+8]))
		maker, _ = readTag(head, tiff, ifd0, 0x010f, order)
		model, _ = readTag(head, tiff, ifd0, 0x0110, order)
		if sub := subIFD(head, tiff, ifd0, order); sub > 0 {
			shot.FNumber = readRational(head, tiff, sub, tagFNumber, order)
			shot.Exposure = readRational(head, tiff, sub, tagExposureTime, order)
			shot.ISO, _ = readShort(head, tiff, sub, tagISO, order)
			shot.Focal = readRational(head, tiff, sub, tagFocalLength, order)
		}
	}
	maker, model = printed(maker), printed(model)
	if len(model) >= len(maker) && strings.EqualFold(model[:len(maker)], maker) {
		return model, shot
	}
	return strings.TrimSpace(maker + " " + model), shot
}

// readRational is the first rational of a tag, unsigned or signed as some
// writers give it, 0 when there is none or it divides by 0.
func readRational(data []byte, tiff, ifd int, want uint16, order binary.ByteOrder) float64 {
	var found float64
	eachEntry(data, tiff, ifd, order, func(tag, kind uint16, count uint32, at int) bool {
		if tag != want || (kind != 5 && kind != 10) || count == 0 { // RATIONAL, SRATIONAL: always pointed at
			return false
		}
		valueAt := tiff + int(order.Uint32(data[at+8:at+12]))
		if valueAt < 0 || valueAt > len(data)-8 {
			return true
		}
		n, d := float64(order.Uint32(data[valueAt:])), float64(order.Uint32(data[valueAt+4:]))
		if kind == 10 {
			n, d = float64(int32(order.Uint32(data[valueAt:]))), float64(int32(order.Uint32(data[valueAt+4:])))
		}
		if d != 0 {
			found = n / d
		}
		return true
	})
	return found
}

// printed is an EXIF text to its first NUL, without what cannot be shown.
func printed(s string) string {
	s, _, _ = strings.Cut(s, "\x00")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s))
}

// Orientation is the EXIF orientation of a JPEG or TIFF, 1 to 8: how the
// pixels must be turned to be seen upright. 1, as is, when there is none.
func Orientation(path string) int {
	head, tiff, order, ok := exifHead(path)
	if !ok {
		return 1
	}
	o, _ := readShort(head, tiff, int(order.Uint32(head[tiff+4:tiff+8])), tagOrientation, order)
	if o < 1 || o > 8 {
		return 1
	}
	return o
}

// IsAdobeRGB says whether the EXIF of the photo at path says its colours are
// Adobe RGB, as a camera set to it does, with no profile: interoperability
// "R03" (the EXIF standard, DCF's option file), its colour space not sRGB.
func IsAdobeRGB(path string) bool {
	head, tiff, order, ok := exifHead(path)
	if !ok {
		return false
	}
	exif := subIFD(head, tiff, int(order.Uint32(head[tiff+4:tiff+8])), order)
	interop, ok := readTagOffset(head, tiff, exif, tagInteropIFD, order)
	if exif == 0 || !ok {
		return false
	}
	index, _ := readTag(head, tiff, interop, 0x0001, order)
	space, _ := readShort(head, tiff, exif, 0xa001, order)
	return index == "R03\x00" && space != 1
}

// millisName is a name that is only the milliseconds since 1970, maybe after
// the app's word, as apps that save an image name it: 1785963041597.png,
// FB_IMG_1785963041597.jpg. The library's own suffix for a name taken twice
// (withSuffix) is not part of it: 1785963041597-2.png.
var millisName = regexp.MustCompile(`^(?:[A-Za-z]+_)*(1\d{12})(?:-\d+)?$`)

// fileDate is what a file says of its own date: its camera's, else the one
// in its name. An import, a phone's backup and its plan all read it so.
func fileDate(path, name string) (time.Time, DateSource, bool) {
	if when, source, ok := cameraDate(path); ok {
		return when, source, true
	}
	return nameDate(name)
}

// nameDate is the date a file's name says (names, millisName), read as a
// clock like a camera's: a guess, since nothing inside the file confirms
// it. A name whose numbers are not a real day, or a day after tomorrow,
// says nothing.
func nameDate(name string) (time.Time, DateSource, bool) {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if m := millisName.FindStringSubmatch(stem); m != nil {
		ms, _ := strconv.ParseInt(m[1], 10, 64)
		when := asClock(time.UnixMilli(ms).In(time.Local))
		return when, FromName, plausible(when)
	}
	for _, n := range names {
		re := n.pattern
		if re.SubexpIndex("y") < 0 {
			continue
		}
		m := re.FindStringSubmatch(stem)
		if m == nil {
			continue
		}
		field := func(group string) int { return numberIn(re, m, group) }
		day, real := dayIn(re, m)
		h, mi, s := 0, 0, 0
		timed := re.SubexpIndex("H") >= 0 && m[re.SubexpIndex("H")] != ""
		if timed {
			h, mi, s = field("H"), field("M"), field("S")
		}
		// A clock of 12 hours: 12 AM is midnight, 12 PM noon.
		if i := re.SubexpIndex("P"); i >= 0 && m[i] != "" && h >= 1 && h <= 12 {
			h %= 12
			if strings.EqualFold(m[i], "PM") {
				h += 12
			}
		}
		when := day.Add(time.Duration(h)*time.Hour + time.Duration(mi)*time.Minute + time.Duration(s)*time.Second)
		if !real || h > 23 || mi > 59 || s > 59 || !plausible(when) {
			return time.Time{}, NoDate, false
		}
		if !timed {
			return when, FromNameDay, true
		}
		if re.SubexpIndex("U") >= 0 {
			when = asClock(when.In(time.Local))
		}
		return when, FromName, true
	}
	return time.Time{}, NoDate, false
}

// numberIn is the number the group of re's match m has, 0 for none.
func numberIn(re *regexp.Regexp, m []string, group string) int {
	v, _ := strconv.Atoi(m[re.SubexpIndex(group)])
	return v
}

// dayIn is the day the groups y, m and d of re's match m say, and whether
// there is such a day.
func dayIn(re *regexp.Regexp, m []string) (time.Time, bool) {
	month, day := numberIn(re, m, "m"), numberIn(re, m, "d")
	when := time.Date(numberIn(re, m, "y"), time.Month(month), day, 0, 0, 0, 0, time.UTC)
	return when, int(when.Month()) == month && when.Day() == day
}

// plausible is a day a digital photo can have been named on: not before
// digital cameras wrote dates in names, not after tomorrow.
func plausible(t time.Time) bool {
	return t.Year() >= 1990 && notAhead(t)
}

// notAhead is whether t is not after tomorrow: a photo is not of a day to come.
func notAhead(t time.Time) bool { return t.Before(time.Now().AddDate(0, 0, 2)) }
