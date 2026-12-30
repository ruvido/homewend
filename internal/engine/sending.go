// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ruvido/homewend/internal/library"
	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/remote"
)

// Destination is where photos are sent by their content: it says which it
// has, and takes the others. A library on another computer is one
// (remote.Client); a storage that only keeps them would be another.
type Destination interface {
	// Have asks about remote.MaxHave hashes at most.
	Have(ctx context.Context, hashes []string) (remote.Held, error)
	// Put sends a file; out, it stays out of the library.
	Put(ctx context.Context, f remote.File, body io.Reader) (out bool, err error)
}

// SendOptions are how a folder is sent.
type SendOptions struct {
	Choice *library.Choice
	// DryRun asks what is lacking, and sends nothing.
	DryRun bool
}

// SendResult is what sending a folder did, or would do.
type SendResult struct {
	Sent   int   `json:"sent"`
	Videos int   `json:"videos"` // of them
	Bytes  int64 `json:"bytes"`
	// Refused are the files the library did not take, by path below the
	// folder, library.MaxOthers at most, and RefusedMore the others.
	Refused     []string `json:"refused,omitempty"`
	RefusedMore int      `json:"refused_more,omitempty"`
	// Takeout and Beside stay (library.Departing).
	Takeout int `json:"takeout,omitempty"`
	Beside  int `json:"beside,omitempty"`
	library.Counts
}

// senders is how many files travel at once: enough to fill a line with a
// long way to go, few enough for the library, which places them one by one.
const senders = 4

// awayFor is how long a library that does not answer is tried again before
// the run ends, and awayFirst the first wait, doubled at each.
var awayFor, awayFirst = 10 * time.Minute, time.Second

// patient does call again while the destination is away.
func patient(ctx context.Context, emit progress.Func, call func() error) error {
	since, wait := time.Now(), awayFirst
	for {
		err := call()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.As(err, new(remote.AwayError)) || time.Since(since) > awayFor {
			return err
		}
		emit.Emit(progress.Event{Stage: progress.Away, Note: err.Error()})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait = min(2*wait, 30*time.Second)
	}
}

// Send brings to to the photos and videos of dir it lacks: each is read here
// to know its content, to is asked, and only what it has not travels.
// Nothing in dir is changed. Stopped, it is run again: what arrived is asked
// for and found, and what was read is not read again.
func Send(ctx context.Context, dir string, to Destination, how SendOptions, emit progress.Func) (SendResult, error) {
	var mu sync.Mutex // the senders speak at once
	say := progress.Func(func(e progress.Event) {
		mu.Lock()
		defer mu.Unlock()
		emit.Emit(e)
	})
	dir, folder, err := readFolder(ctx, dir, nil, say)
	if err != nil {
		return SendResult{}, err
	}
	going, err := folder.Departing(ctx, how.Choice, say)
	out := SendResult{Counts: going.Counts, Takeout: going.Takeout, Beside: going.Beside}
	if err != nil {
		return out, err
	}
	// The folder went away while it was read: its files are not unreadable,
	// they are to come.
	still := func(err error) error {
		if _, gone := os.Stat(dir); gone != nil && !errors.Is(err, context.Canceled) {
			return FolderGoneError{Dir: dir}
		}
		return err
	}
	type file struct {
		library.ToSend
		hash string
	}
	kept := keptHashes(dir)
	var total, done int64
	for _, f := range going.Files {
		total += f.Size
	}
	var files []file
	seen := map[string]bool{}
	for i, f := range going.Files {
		if err := ctx.Err(); err != nil {
			kept.save()
			return out, err
		}
		tell := func(n int64) {
			say.Emit(progress.Event{Stage: progress.Hash, N: i + 1, Of: len(going.Files), Name: filepath.Base(f.Path), Done: done + n, Total: total})
		}
		tell(0)
		hash, err := kept.of(ctx, f.Path, tell)
		done += f.Size
		switch {
		case ctx.Err() != nil:
		case err != nil:
			out.Unreadable++
		case seen[hash]:
			out.Twins++
		default:
			seen[hash] = true
			files = append(files, file{f, hash})
		}
	}
	kept.save()
	if err := still(ctx.Err()); err != nil {
		return out, err
	}

	var lacking []file
	for some := range slices.Chunk(files, remote.MaxHave) {
		hashes := make([]string, len(some))
		for i, f := range some {
			hashes[i] = f.hash
		}
		var held remote.Held
		if err := patient(ctx, say, func() (err error) { held, err = to.Have(ctx, hashes); return err }); err != nil {
			return out, err
		}
		has, stays := map[string]bool{}, map[string]bool{}
		for _, h := range held.Have {
			has[h] = true
		}
		for _, h := range held.Out {
			stays[h] = true
		}
		for _, f := range some {
			switch {
			case has[f.hash]:
				out.InLibrary++
			case stays[f.hash]:
				out.Deleted++
			default:
				lacking = append(lacking, f)
			}
		}
	}
	total = 0
	for _, f := range lacking {
		total += f.Size
	}
	say.Emit(progress.Event{Stage: progress.Found, N: len(lacking), Of: len(files), Total: total})
	counted := func(f file) {
		out.Sent++
		out.Bytes += f.Size
		if library.IsVideo(f.Path) {
			out.Videos++
		}
	}
	if how.DryRun {
		for _, f := range lacking {
			counted(f)
		}
		out.Ended(out.Sent)
		return out, nil
	}

	run, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var tally sync.Mutex
	var moved int64
	var ended int
	var refused []string
	last := time.Now()
	move := func(n int64) {
		tally.Lock()
		moved += n
		due := time.Since(last) > 200*time.Millisecond
		if due {
			last = time.Now()
		}
		at := moved
		tally.Unlock()
		if due {
			say.Emit(progress.Event{Stage: progress.Moved, Done: at, Total: total})
		}
	}
	queue := make(chan file)
	var working sync.WaitGroup
	for range senders {
		working.Go(func() {
			for f := range queue {
				rel, _ := filepath.Rel(dir, f.Path)
				rel = filepath.ToSlash(rel)
				say.Emit(progress.Event{Stage: progress.Sending, Name: rel, Total: f.Size})
				stays, err := sendOne(run, to, f.ToSend, f.hash, kept, say, move)
				if run.Err() != nil {
					return
				}
				tally.Lock()
				note := ""
				switch {
				case err == nil && stays:
					out.Deleted++
					note = "deleted"
				case err == nil:
					counted(f)
				case errors.Is(err, errUnread):
					out.Unreadable++
					note = "unreadable"
				case errors.Is(err, remote.ErrRefused), errors.Is(err, remote.ErrChanged):
					refused = append(refused, rel)
					note = err.Error()
				default:
					tally.Unlock()
					stop(err)
					return
				}
				ended++
				e := progress.Event{Stage: progress.Sent, N: ended, Of: len(lacking), Name: rel, Done: moved, Total: total, Note: note}
				tally.Unlock()
				say.Emit(e)
			}
		})
	}
feed:
	for _, f := range lacking {
		select {
		case queue <- f:
		case <-run.Done():
			break feed
		}
	}
	close(queue)
	working.Wait()
	kept.save()
	slices.Sort(refused)
	if n := len(refused) - library.MaxOthers; n > 0 {
		refused, out.RefusedMore = refused[:library.MaxOthers], n
	}
	out.Refused = refused
	if err := still(context.Cause(run)); err != nil {
		return out, err
	}
	out.Ended(out.Sent)
	return out, nil
}

// errUnread is a file of the folder that could not be read, not one that
// could not be sent.
var errUnread = errors.New("the file could not be read")

// sendOne sends the file f, trying again while to is away. One whose bytes
// are not its hash's was changed since it was read: it is read again, once.
func sendOne(ctx context.Context, to Destination, f library.ToSend, hash string, kept *hashesKept, emit progress.Func, move func(int64)) (out bool, err error) {
	for again := false; ; again = true {
		err = patient(ctx, emit, func() error {
			file, err := os.Open(f.Path)
			if err != nil {
				return fmt.Errorf("%w: %w", errUnread, err)
			}
			defer file.Close()
			info, err := file.Stat()
			if err != nil {
				return fmt.Errorf("%w: %w", errUnread, err)
			}
			if info.Size() != f.Size {
				return remote.ErrChanged
			}
			body := &leaving{Reader: file, moved: move}
			out, err = to.Put(ctx, remote.File{Hash: hash, Name: filepath.Base(f.Path), Size: f.Size, Saved: f.Saved, Folder: f.Folder}, body)
			n, unread := body.said()
			if err == nil {
				// Known by the library meanwhile, it is not read whole.
				move(f.Size - n)
				return nil
			}
			move(-n) // to be sent again, or never
			if unread != nil {
				return fmt.Errorf("%w: %w", errUnread, unread)
			}
			return err
		})
		if !errors.Is(err, remote.ErrChanged) || again {
			return out, err
		}
		info, serr := os.Stat(f.Path)
		if serr != nil {
			return false, errUnread
		}
		kept.forget(f.Path)
		if hash, serr = kept.of(ctx, f.Path, nil); serr != nil {
			return false, errUnread
		}
		f.Size = info.Size()
	}
}

// leaving counts what is read of a file on its way, and keeps why it could not be. The
// transport may read on a moment after the call has ended.
type leaving struct {
	io.Reader
	moved  func(int64)
	mu     sync.Mutex
	n      int64
	err    error
	closed bool
}

func (r *leaving) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, io.ErrClosedPipe
	}
	n, err := r.Reader.Read(p)
	r.n += int64(n)
	r.moved(int64(n))
	if err != nil && err != io.EOF {
		r.err = err
	}
	return n, err
}

// said ends the reading, and is how far it went.
func (r *leaving) said() (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	return r.n, r.err
}

// hashesKept are the contents of a folder's files as they were read, kept on
// this computer's disk between runs: a file whose size and time are as they
// were is not read again. A library checks every file it receives, so one
// changed under both is not taken for another.
type hashesKept struct {
	mu    sync.Mutex
	path  string // "" is kept nowhere
	files map[string]hashKept
	saved time.Time
	new   bool
}

type hashKept struct {
	Size int64  `json:"size"`
	Mod  int64  `json:"mod"` // nanoseconds
	Hash string `json:"hash"`
}

// saveEvery is how much reading a run killed may lose.
const saveEvery = time.Minute

func keptHashes(dir string) *hashesKept {
	k := &hashesKept{files: map[string]hashKept{}, saved: time.Now()}
	cache, err := os.UserCacheDir()
	if err != nil {
		return k
	}
	k.path = filepath.Join(cache, "homewend", "read", hashText(dir)[:16]+".json")
	if files, err := readJSON[map[string]hashKept](k.path); err == nil && files != nil {
		k.files = files
	}
	return k
}

func (k *hashesKept) of(ctx context.Context, path string, read func(int64)) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	k.mu.Lock()
	was, ok := k.files[path]
	k.mu.Unlock()
	if ok && was.Size == info.Size() && was.Mod == info.ModTime().UnixNano() {
		return was.Hash, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	sum := sha256.New()
	var n int64
	last, buf := time.Now(), make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		m, err := file.Read(buf)
		sum.Write(buf[:m])
		n += int64(m)
		if read != nil && time.Since(last) > 200*time.Millisecond {
			last = time.Now()
			read(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	hash := hex.EncodeToString(sum.Sum(nil))
	k.mu.Lock()
	k.files[path] = hashKept{info.Size(), info.ModTime().UnixNano(), hash}
	k.new = true
	due := time.Since(k.saved) > saveEvery
	k.mu.Unlock()
	if due {
		k.save()
	}
	return hash, nil
}

func (k *hashesKept) forget(path string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.files, path)
}

// save keeps them; not kept, they are read again, and that is all.
func (k *hashesKept) save() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.saved = time.Now()
	if k.path != "" && k.new && writeJSONAs(k.path, k.files, 0o600) == nil {
		k.new = false
	}
}

// RemoteLibraries are the libraries on other computers this one is paired
// with, kept with their tokens for the user alone.
func RemoteLibraries() ([]remote.Library, error) {
	path, err := remotePath()
	if err != nil {
		return nil, err
	}
	return readJSON[[]remote.Library](path)
}

func remotePath() (string, error) {
	dir, err := configDir()
	return filepath.Join(dir, "libraries.json"), err
}

// OnlyRemote is the name of the library photos go to unasked: the one this
// computer is paired with, when it has none of its own; else "".
func OnlyRemote() (string, error) {
	own, err := DefaultLibrary()
	if err != nil || own != "" {
		return "", err
	}
	all, err := RemoteLibraries()
	if err != nil || len(all) != 1 {
		return "", err
	}
	return all[0].Name, nil
}

// ErrNoSuchLibrary is a name no paired library has.
var ErrNoSuchLibrary = errors.New("not paired with a library of that name")

// RemoteLibrary is the paired library called name, in any case.
func RemoteLibrary(name string) (remote.Library, error) {
	all, err := RemoteLibraries()
	if err != nil {
		return remote.Library{}, err
	}
	i := slices.IndexFunc(all, func(l remote.Library) bool { return strings.EqualFold(l.Name, name) })
	if i < 0 {
		return remote.Library{}, ErrNoSuchLibrary
	}
	return all[i], nil
}

// PairWith pairs this computer with the library p is of, and keeps it as
// name, in the place of one of that name.
func PairWith(ctx context.Context, p remote.Pairing, name string) (remote.Library, error) {
	device, err := os.Hostname()
	if err != nil || device == "" {
		device = "computer"
	}
	// Read first: a code is good once, and is not spent for nothing.
	all, err := RemoteLibraries()
	if err != nil {
		return remote.Library{}, err
	}
	lib, err := remote.Pair(ctx, p, name, device)
	if err != nil {
		return lib, err
	}
	path, err := remotePath()
	if err != nil {
		return lib, err
	}
	all = slices.DeleteFunc(all, func(l remote.Library) bool { return strings.EqualFold(l.Name, lib.Name) })
	return lib, writeJSONAs(path, append(all, lib), 0o600)
}
