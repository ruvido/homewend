// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package progress is the one way every stage says what it is doing. The CLI,
// the MCP server and the interface read the same events, so none of them has
// to know how a stage works to show it.
package progress

// The stages an event can come from.
const (
	Counting      = "counting"       // the account's photos are being counted on Google; the job waits for it
	Checking      = "checking"       // Google is being asked whether it accepts the session
	SignIn        = "sign-in"        // the browser is open, waiting for the user to sign in
	SessionReady  = "session-ready"  // signed in; Takeout is opened out of sight, once, for its own cookies
	Prepare       = "prepare"        // the account's download address is being obtained from Google, out of sight; Google may ask for the password
	FirstDownload = "first-download" // Google did ask: the browser is open on its password page; Name is the account
	Request       = "request"        // an export is being asked for
	Waiting       = "waiting"        // Google is preparing the export; Name is its job
	InLibrary     = "in-library"     // the export is already all in this library: nothing to download, only to check
	Ready         = "ready"          // the export is ready and its download starts; Of counts its parts, manifest included, Total their bytes
	Download      = "download"       // a part starts or resumes; Done and Total are bytes
	Receiving     = "receiving"      // bytes of a part are arriving, at most once a second; Done and Total are bytes
	Downloaded    = "downloaded"     // a part is complete on disk
	Already       = "already"        // a part a run before brought, counted and not downloaded again; N, Of and Total as for downloaded
	Short         = "short"          // a transfer stopped early; the bytes on disk are kept
	Retry         = "retry"          // the network did not answer and will be tried again; N counts, Note says why
	Damaged       = "damaged"        // a part failed its check on unpacking and is downloaded again; Total is its size
	Unpack        = "unpack"         // a part is being opened
	Place         = "place"          // a photo is being placed in the library
	Catalog       = "catalog"        // an app's library is read, its photos N of Of, before a look compares them
	Read          = "read"           // a file of a folder to import is being read; N of Of
	Compare       = "compare"        // an app's previews and the originals of their names are seen, to tell which are one photo; N of Of pictures
	Copy          = "copy"           // a file of a folder is being brought into the library; N of Of, Name the file, Done of Total its bytes
	Keep          = "keep"           // once a folder's photos are in, a file its app kept beside them is copied into the library; N of Of
	Moved         = "moved"          // of a folder imported, the bytes gone through so far, Done of Total: for its pace and the time left
	Filed         = "filed"          // a file of a folder is in the library, checked; Name is its year and N its month, or "" and 0 when it has no date; Note is "video" for a video, "raw" for a camera's raw file
	Unassigned    = "unassigned"     // photos that have arrived and wait for their date, shown in the library's unassigned folder: N of them
	Year          = "year"           // one year of the export: Name is the year, Of the photos Google lists for it, N those that have arrived, filed or waiting in unassigned
	Busy          = "busy"           // another run is placing photos in the library: this one waits for its turn
	Hash          = "hash"           // a file is read to know its content, to ask another computer's library for it; N of Of, Done of Total the bytes of all
	Found         = "found"          // that library answered: it lacks N of Of files, Total bytes
	Count         = "count"          // of a folder sent to that library, N of what Name says: photos, videos, albums, app (Note its name), in-library, deleted, twins, left-out, unreadable; Total their bytes
	Sending       = "sending"        // a file, Name, is on its way to that library, Done of its Total bytes gone
	Sent          = "sent"           // it is there, or Note says why not; N of Of
	Away          = "away"           // that library does not answer, and is tried again; Note says why
	Update        = "update"         // a new homewend is arriving; Done and Total are bytes
)

// Event is one thing that happened. Fields that do not apply are left empty.
type Event struct {
	Stage string `json:"stage"`
	N     int    `json:"n,omitempty"`
	Of    int    `json:"of,omitempty"`
	Name  string `json:"name,omitempty"`
	Done  int64  `json:"done,omitempty"`
	Total int64  `json:"total,omitempty"`
	Note  string `json:"note,omitempty"`
}

// Func receives events. A nil Func is valid and receives nothing.
type Func func(Event)

// Emit sends e, if anyone is listening.
func (f Func) Emit(e Event) {
	if f != nil {
		f(e)
	}
}
