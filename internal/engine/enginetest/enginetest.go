// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package enginetest points the engine's files away from the user's.
package enginetest

import "testing"

// Config makes a config directory of the test's own. os.UserConfigDir reads
// XDG_CONFIG_HOME on Linux, HOME on macOS and AppData on Windows: each is
// pointed away from the user's. The caller waits for the engine's work in the
// background (engine.Settle) before the folders go.
func Config(t testing.TB) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AppData", root)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
}
