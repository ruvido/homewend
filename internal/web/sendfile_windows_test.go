// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// A file another holds for a moment, as Windows does one just renamed, is
// waited for: http.ServeFile says that there is none.
func TestAFileHeldForAMomentIsSent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(path, []byte("picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	held, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, func() { windows.CloseHandle(held) })
	w := httptest.NewRecorder()
	sendFile(w, httptest.NewRequest("GET", "/", nil), path)
	if w.Code != 200 || w.Body.String() != "picture" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
