// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"os"
	"testing"
)

// The tests' catalogs do not wait for the disk at every write: that is for a
// power cut, which no test makes, and on Windows it took most of their time. A
// program killed loses nothing by it.
func TestMain(m *testing.M) {
	waiting += "&_pragma=synchronous(OFF)"
	os.Exit(m.Run())
}
