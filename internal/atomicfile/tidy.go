// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package atomicfile

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// started is when this run began: a temporary file from before is one a
// crash left half written, never one being written. A second earlier, as a
// file's time comes from the kernel's coarser clock: one made in the first
// tick of the run may say a time before it.
var started = time.Now().Add(-time.Second)

// leftovers are, by folder, the temporary files a crash left there, read
// once a run: a folder of photos is read once, not once for each sidecar.
var leftovers = struct {
	sync.Mutex
	in map[string][]string
}{in: map[string][]string{}}

// Tidy removes what a crash before this run left of Write's to path. Not in
// Write itself: a thumbnail's folder is tidied whole as the app starts.
func Tidy(path string) {
	dir, prefix := filepath.Dir(path), filepath.Base(path)+"."
	leftovers.Lock()
	defer leftovers.Unlock()
	names, read := leftovers.in[dir]
	if !read {
		names = []string{}
		// Not a Glob: a library's path may hold its pattern characters.
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), ".tmp") {
				continue
			}
			if info, err := f.Info(); err == nil && info.ModTime().Before(started) {
				names = append(names, f.Name())
			}
		}
	}
	left := names[:0]
	for _, name := range names {
		if strings.HasPrefix(name, prefix) {
			os.Remove(filepath.Join(dir, name))
		} else {
			left = append(left, name)
		}
	}
	leftovers.in[dir] = left
}
