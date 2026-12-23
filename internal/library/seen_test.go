// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"context"
	"image"
	"image/jpeg"
	"os"
)

// Package thumb, which reads this one, is what sees a picture in the app: here
// a JPEG as it is.
func init() {
	Picture = func(_ context.Context, path string, _ int) (image.Image, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return jpeg.Decode(f)
	}
}
