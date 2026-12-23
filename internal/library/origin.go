// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"regexp"
	"strings"
)

// Origin says where a photo came from: a camera, a messaging app, a screenshot.
//
// It matters because a modern library is not what people picture. On the
// 344 GB export measured here, **9,513 of 38,584 distinct files came from
// WhatsApp** — a quarter of a lifetime's "photos" are pictures other people
// sent — plus 962 from Telegram, 172 screenshots and 65 from Signal. Rescuing
// all of it is right; showing it all mixed together is not, and neither is
// making someone scroll past six thousand forwarded memes to find their
// daughter's birthday.
//
// So the library keeps everything and tells the user what it is.
type Origin string

const (
	OriginCamera     Origin = "camera"
	OriginWhatsApp   Origin = "whatsapp"
	OriginSignal     Origin = "signal"
	OriginTelegram   Origin = "telegram"
	OriginInstagram  Origin = "instagram"
	OriginScreenshot Origin = "screenshot"
	OriginApp        Origin = "app"   // an app Google names, none of the above, its name no convention either
	OriginOther      Origin = "other" // nothing says
)

// FromMessaging reports whether a photo arrived through a chat rather than a
// lens. Screenshots are not messaging, but they belong to the same "not really
// a photograph" pile and the user usually wants them treated alike.
func (o Origin) FromMessaging() bool {
	switch o {
	case OriginWhatsApp, OriginSignal, OriginTelegram:
		return true
	}
	return false
}

// Google records the app that produced the file in the sidecar, as an Android
// package name. That is an authoritative answer, in no language, and it beats
// any amount of filename guessing — which is what every other tool does.
var packageOrigins = map[string]Origin{
	"com.whatsapp":                    OriginWhatsApp,
	"com.whatsapp.w4b":                OriginWhatsApp, // WhatsApp Business
	"org.thoughtcrime.securesms":      OriginSignal,
	"org.telegram.messenger":          OriginTelegram,
	"org.telegram.messenger.web":      OriginTelegram,
	"org.telegram.plus":               OriginTelegram,
	"com.instagram.android":           OriginInstagram,
	"com.android.systemui":            OriginScreenshot,
	"com.google.android.GoogleCamera": OriginCamera,
	"com.android.camera":              OriginCamera,
	"com.android.camera2":             OriginCamera,
	"com.sec.android.app.camera":      OriginCamera, // Samsung
	"net.sourceforge.opencamera":      OriginCamera,
}

// The names apps give their files, the fallback for iOS exports and for the
// years before Google recorded the app: where each came from and, in many,
// the date. Each is a naming convention the app itself imposes, not a
// guess: WhatsApp really does name every image IMG-<date>-WA<counter>. The
// date's groups are named y, m, d and, where the name has the time, H, M, S
// (nameDate), U where they are UTC; a name with no origin here says only its
// date.
var names = []struct {
	pattern *regexp.Regexp
	origin  Origin
}{
	{regexp.MustCompile(`(?i)^(IMG|VID|AUD|PTT|STK|DOC)-(?P<y>\d{4})(?P<m>\d{2})(?P<d>\d{2})-WA\d+`), OriginWhatsApp},
	// WhatsApp on a computer: "WhatsApp Image 2026-08-26 at 15.21.50.jpeg".
	{regexp.MustCompile(`(?i)^WhatsApp (Image|Video) (?P<y>\d{4})-(?P<m>\d{2})-(?P<d>\d{2}) at (?P<H>\d{1,2})\.(?P<M>\d{2})\.(?P<S>\d{2})(?:[\s\x{202f}](?P<P>AM|PM))?`), OriginWhatsApp},
	{regexp.MustCompile(`(?i)^signal-(?P<y>\d{4})-(?P<m>\d{2})-(?P<d>\d{2})(?:-(?P<H>\d{2})-?(?P<M>\d{2})-?(?P<S>\d{2}))?`), OriginSignal},
	{regexp.MustCompile(`(?i)^(photo|video)_(?P<y>\d{4})-(?P<m>\d{2})-(?P<d>\d{2})_(?:(?P<H>\d{2})-(?P<M>\d{2})-(?P<S>\d{2}))?`), OriginTelegram},
	{regexp.MustCompile(`(?i)^(photo|video)_\d+@(?P<d>\d{2})-(?P<m>\d{2})-(?P<y>\d{4})`), OriginTelegram},
	{regexp.MustCompile(`(?i)^(screenshot|screen_shot|schermata|captura|bildschirmfoto)[_\- ]`), OriginScreenshot},
	{regexp.MustCompile(`(?i)^(IMG|DSC|DSCF|DSCN|PXL|MVIMG|P|GOPR|DJI)[_\-]?\d{3,}`), OriginCamera},
	{regexp.MustCompile(`(?i)^\d{5}(IMG|PORTRAIT)_\d{5}_BURST`), OriginCamera}, // Pixel bursts
	// A Pixel's clock is UTC: of 4,956 in a real export, 4,943 were, to the
	// second or two, and none was local.
	{regexp.MustCompile(`^(?P<U>PXL_)(?P<y>\d{4})(?P<m>\d{2})(?P<d>\d{2})_(?P<H>\d{2})(?P<M>\d{2})(?P<S>\d{2})`), ""},
	// A phone's camera and screenshots, seen with no date inside the file:
	// 20260826_152150, IMG_20261121_121457_504, Screenshot_20260826-152150.
	{regexp.MustCompile(`^(?:[A-Za-z]+[_-])?(?P<y>\d{4})(?P<m>\d{2})(?P<d>\d{2})[_-](?P<H>\d{2})(?P<M>\d{2})(?P<S>\d{2})`), ""},
	// As GooglePhotosTakeoutHelper reads them: Screenshot_2019-04-16-11-19-37-232,
	// 2016_01_30_11_49_15, 00004XTR_00004_BURST20190216172030.
	{regexp.MustCompile(`^(?:[A-Za-z]+[_-])?(?P<y>\d{4})[-_](?P<m>\d{2})[-_](?P<d>\d{2})[-_](?P<H>\d{2})[-_](?P<M>\d{2})[-_](?P<S>\d{2})`), ""},
	// A day, then the person's words: "20141228-wedding-1562", "2014-12-28 wedding".
	{regexp.MustCompile(`^(?P<y>\d{4})(?P<m>\d{2})(?P<d>\d{2})(?:[-_ ]|$)`), ""},
	{regexp.MustCompile(`^(?P<y>\d{4})[-_.](?P<m>\d{2})[-_.](?P<d>\d{2})(?:\D|$)`), ""},
	{regexp.MustCompile(`_BURST(?P<y>\d{4})(?P<m>\d{2})(?P<d>\d{2})(?P<H>\d{2})(?P<M>\d{2})(?P<S>\d{2})`), ""},
}

// OriginOf works out where a file came from, preferring what Google recorded
// over what the name suggests.
func OriginOf(packageName, filename string) Origin {
	if origin, ok := packageOrigins[packageName]; ok {
		return origin
	}
	base := strings.TrimSpace(filename)
	for _, candidate := range names {
		if candidate.origin != "" && candidate.pattern.MatchString(base) {
			return candidate.origin
		}
	}
	// Google Photos itself says nothing of where a file came from.
	if packageName != "" && packageName != "com.google.android.apps.photos" {
		// A package we do not recognise is still not a camera, and pretending
		// otherwise would file a banking app's receipt among the holidays.
		return OriginApp
	}
	return OriginOther
}
