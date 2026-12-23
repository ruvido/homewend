// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package raw develops camera raw files with homewend-raw, a helper program
// built from LibRaw (tools/libraw), as thumb runs ffmpeg for videos: a
// program of its own and not cgo, so the engine still cross-compiles.
package raw

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Version is how raw files are developed and printed here: raised by a
// change that shows, it has what an older one made made again, under other
// names (docs/architecture.md).
const Version = 3

// ErrNoHelper is homewend-raw found neither beside the engine nor on the PATH.
var ErrNoHelper = errors.New("raw photos need homewend-raw, which is not installed")

// errUnlike is a raw file whose embedded JPEG is not a picture of its raw
// data, which the look cannot then be fitted to.
var errUnlike = errors.New("the raw file's embedded picture is not of its raw data")

// timeout is how long one file asked for may take: a 26 MP file takes 15 s
// on four cores. One in the background, at the lowest priority, waits for the
// CPU as long as others need it (26 MP took 12 min under load): it is limited
// in CPU time instead, cpuLimit, about ten times what 26 MP uses.
var timeout, cpuLimit = 2 * time.Minute, 3 * time.Minute

// Image is the developed photo: linear ProPhoto RGB, 16 bits a sample, rows
// top to bottom as the sensor has them, not turned. Three samples a pixel and
// not image.RGBA64's four: a 40 MP photo is 240 MB as it is.
type Image struct {
	Width, Height int
	Pix           []uint16
	// cores are those developing it may take, 0 for all: one, decoded in
	// the background, so it does not take the window's.
	cores int
}

// Meta is what the helper read from the file besides the pixels.
type Meta struct {
	Model string
	// ExposureShift is how many stops the camera exposed under what it
	// metered (Fuji's RawExposureBias, Canon's highlight tone priority).
	ExposureShift float64 `json:"exposure_shift"`
	// Frame is the size of the camera's own picture, in the middle of the
	// sensor's, as the raw file says; zero if it does not.
	Frame struct{ Width, Height int }
	// RGBCam takes the camera's RGB to linear sRGB.
	RGBCam [3][3]float64 `json:"rgb_cam"`
}

// Mode is how a file is decoded: developed, or as a film negative to invert,
// whole or at half the size.
type Mode string

const (
	Developed    Mode = ""
	Negative     Mode = "-negative"
	NegativeHalf Mode = "-negative-half"
)

// For is m for a picture long pixels on its long side, 0 for all: at half
// the size when that is as long, which the helper knows once it has read
// the file. A 26 MP file decodes in a sixth of the time, as close to the
// camera's JPEG (docs/architecture.md).
func (m Mode) For(long int) Mode {
	if long <= 0 {
		return m
	}
	return Mode(fmt.Sprintf("%s-fit=%d", m, long))
}

// cameraFrame is the camera's own picture in img, in the middle of the
// sensor's, as meta says, halved in a decode at half the size; the whole
// when it does not say.
func cameraFrame(img *Image, meta *Meta) image.Rectangle {
	w, h := meta.Frame.Width, meta.Frame.Height
	if img.Width < w {
		w, h = w/2, h/2
	}
	if w <= 0 || h <= 0 || w > img.Width || h > img.Height {
		return image.Rect(0, 0, img.Width, img.Height)
	}
	return image.Rect(0, 0, w, h).Add(image.Pt((img.Width-w)/2, (img.Height-h)/2))
}

// header is the helper's first line.
type header struct {
	Width, Height int
	Meta
}

// extensions are the camera raw files LibRaw reads and this app develops,
// where the helper is installed, fitted to the JPEG each embeds (look.go).
var extensions = map[string]bool{
	".dng": true, ".cr2": true, ".cr3": true, ".nef": true, ".arw": true, ".raf": true,
	".orf": true, ".rw2": true, ".pef": true, ".srw": true,
}

// Is says whether the file name is a camera's raw file, by its extension.
func Is(name string) bool { return extensions[strings.ToLower(filepath.Ext(name))] }

// starts is, by its path, whether a helper found starts: tried once, as a
// list of photos asks each time.
var starts sync.Map

// Installed says whether raw files can be developed here: the helper is
// there and starts. One that the system cannot run is none.
func Installed() bool {
	helper, err := find()
	if err != nil {
		return false
	}
	if ok, tried := starts.Load(helper); tried {
		return ok.(bool)
	}
	// Given no file, it says how it is used and exits with 2.
	var exit *exec.ExitError
	ok := errors.As(exec.Command(helper).Run(), &exit) && exit.ExitCode() == 2
	starts.Store(helper, ok)
	return ok
}

// Develop decodes the raw file at path as mode says; in the background, at
// the lowest priority the system has, with no time limit but its CPU's. A
// TIFF is a scanned negative, decoded here (scan), whole but for NegativeHalf.
//
// shortcut: a TIFF's decode is not stopped by ctx, 1-3 s a scan; stopped
// in rows if a background one is seen holding the window up.
func Develop(ctx context.Context, path string, mode Mode, background bool) (*Image, *Meta, error) {
	if IsTIFF(path) {
		img, meta, err := scan(path, mode)
		if err == nil && background {
			img.cores = 1
		}
		return img, meta, err
	}
	helper, err := find()
	if err != nil {
		return nil, nil, err
	}
	if !background {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, helper, path)
	if mode != Developed {
		cmd = exec.CommandContext(ctx, helper, string(mode), path)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	tied(cmd)
	started := func() {}
	if background {
		started = idle(cmd)
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("homewend-raw: %w", err)
	}
	started()
	if background {
		cpuLimited(cmd, cpuLimit)
	}
	img, meta, readErr := read(bufio.NewReader(stdout))
	// Drained, so an error in the middle still lets the helper exit.
	io.Copy(io.Discard, stdout)
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, nil, fmt.Errorf("homewend-raw %s: %w: %s", filepath.Base(path), err, strings.TrimSpace(stderr.String()))
	}
	if readErr != nil {
		return nil, nil, fmt.Errorf("homewend-raw %s: %w", filepath.Base(path), readErr)
	}
	if background {
		img.cores = 1
	}
	return img, meta, nil
}

// TooLarge is a picture's size not given the memory, as the helper refuses
// it: a header that lies, or more than 200 MP.
func TooLarge(w, h int) bool {
	return w <= 0 || h <= 0 || w > 65535 || h > 65535 || float64(w)*float64(h) > 200e6
}

// Preview is the JPEG the camera embedded in the raw file at path, as the
// helper finds it in any make's file: the smallest long pixels on its long
// side, else the largest; the largest for 0.
func Preview(ctx context.Context, path string, long int) ([]byte, error) {
	helper, err := find()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	mode := "-preview"
	if long > 0 {
		mode = fmt.Sprintf("-preview=%d", long)
	}
	cmd := exec.CommandContext(ctx, helper, mode, path)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	tied(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("homewend-raw %s: %w: %s", filepath.Base(path), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// read reads the helper's output: a line of JSON, then the pixels.
func read(r *bufio.Reader) (*Image, *Meta, error) {
	line, err := r.ReadBytes('\n')
	if err != nil {
		return nil, nil, err
	}
	var h header
	if err := json.Unmarshal(line, &h); err != nil {
		return nil, nil, err
	}
	if TooLarge(h.Width, h.Height) {
		return nil, nil, fmt.Errorf("size %dx%d", h.Width, h.Height)
	}
	pix := make([]uint16, h.Width*h.Height*3)
	// The helper writes its machine's byte order, and runs on this machine:
	// every system the app is built for is little-endian. In pieces, not
	// binary.Read, which would hold all the bytes a second time.
	buf := make([]byte, 1<<16)
	for i := 0; i < len(pix); {
		n := min(len(buf), 2*(len(pix)-i))
		if _, err := io.ReadFull(r, buf[:n]); err != nil {
			return nil, nil, err
		}
		for j := 0; j < n; j += 2 {
			pix[i] = binary.LittleEndian.Uint16(buf[j:])
			i++
		}
	}
	return &Image{Width: h.Width, Height: h.Height, Pix: pix}, &h.Meta, nil
}

// find finds the helper.
func find() (string, error) {
	p, err := Program("homewend-raw")
	if err != nil {
		return "", ErrNoHelper
	}
	return p, nil
}

// Program finds a program the desktop app ships, beside the engine, else on
// the PATH, where the command line alone has it: the helper, and thumb's
// ffmpeg.
func Program(name string) (string, error) {
	if exe, err := os.Executable(); err == nil {
		if p, err := exec.LookPath(filepath.Join(filepath.Dir(exe), name)); err == nil {
			return p, nil
		}
	}
	return exec.LookPath(name)
}
