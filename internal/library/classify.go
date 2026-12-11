// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package library

import (
	"cmp"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ruvido/homewend/internal/progress"
	"github.com/ruvido/homewend/internal/raw"
)

// GroupKind is what a group of a folder's photos is, and so whether it comes
// in unless the person says otherwise.
type GroupKind string

const (
	// Camera files: they come in.
	Photos GroupKind = "photos"
	// Images with no camera's date: sent, received, saved, screenshots,
	// maybe copies. They stay out until ticked.
	Unsure GroupKind = "unsure"
	// A project's folder — code, a website — whose images are mostly its
	// own icons and pictures. It stays out; photos in it can be picked.
	Project GroupKind = "project"
	// An app's own previews of photos kept elsewhere. They stay out.
	Previews GroupKind = "previews"
)

// projectMarks are the files and folders that make a folder a project:
// what a version control or a build tool keeps at a project's top.
var projectMarks = []string{
	".git", ".hg", ".svn", "node_modules", "package.json", "go.mod", "Cargo.toml",
	"pyproject.toml", "setup.py", "requirements.txt", "pom.xml", "build.gradle",
	"Gemfile", "composer.json", "CMakeLists.txt",
}

// projectSuffixes are folders an IDE makes a project's top with.
var projectSuffixes = []string{".xcodeproj", ".xcworkspace", ".sln"}

// Group is photos of a folder that go together: its own photos, a project
// and everything in it, an app's previews.
type Group struct {
	Folder string    `json:"folder"` // below the folder imported, with /; "." its top
	Kind   GroupKind `json:"kind"`
	// What made it what it is: "package.json", "Lightroom", "Apple Photos".
	Mark  string   `json:"mark,omitempty"`
	Paths []string `json:"-"`
	// only are an Aperture library's previews whose original is not in its
	// Masters, by path: the only copy, they come in unless the group is
	// chosen out. Nil where a group's previews are not matched to originals.
	only map[string]bool
}

// Choice is which groups come in: those the person left out, and photos
// picked one by one from a group left out. Nil is each group as its kind
// says.
type Choice struct {
	Out  []string `json:"out"`  // group folders left out, but for their photos picked
	In   []string `json:"in"`   // group folders brought in though their kind keeps them out
	Pick []string `json:"pick"` // paths below the folder, from groups left out
}

// In is whether a group comes in by its kind alone.
func (k GroupKind) In() bool { return k == Photos }

// UnknownGroupError is a folder chosen in or out that is no group of the
// folder: a name mistyped, or a folder named from elsewhere.
type UnknownGroupError struct{ Folder string }

func (e UnknownGroupError) Error() string { return e.Folder + " is not a folder of photos here" }

// classify puts each photo and video of f in its group. dated says whether
// a file's camera wrote a date, asked only where it decides: a folder whose
// photos mostly have none is unsure. A folder the choice names that is no
// group is said.
//
// emit hears each date asked, N of Of: a folder of ten thousand photos is a
// minute of reading before anything is copied.
func classify(f Folder, dated func(path string) bool, choice *Choice, emit progress.Func) ([]Group, error) {
	marks := map[string]string{} // folder → its project mark, "" none
	markOf := func(dir string) string {
		if m, ok := marks[dir]; ok {
			return m
		}
		m := ""
		if entries, err := os.ReadDir(dir); err == nil {
		look:
			for _, e := range entries {
				for _, p := range projectMarks {
					if e.Name() == p {
						m = p
						break look
					}
				}
				for _, s := range projectSuffixes {
					if strings.HasSuffix(e.Name(), s) {
						m = e.Name()
						break look
					}
				}
			}
		}
		marks[dir] = m
		return m
	}
	byFolder := map[string]*Group{}
	ofApp := map[string]bool{} // the groups of an app's library
	var order []string
	for _, item := range f.Items {
		folder, kind, mark := groupOf(f.Root, item.Path, markOf)
		// An app's library is photos the person kept: each project a group,
		// all of them in, dated or not.
		if lib, ok := f.appOf(item.Path); ok {
			folder, kind, mark = appGroup(f.Root, lib, item.Path), Photos, lib.App
			ofApp[folder] = true
		}
		g := byFolder[folder]
		if g == nil {
			g = &Group{Folder: folder, Kind: kind, Mark: mark}
			byFolder[folder] = g
			order = append(order, folder)
		}
		g.Paths = append(g.Paths, item.Path)
	}
	// The photos whose date decides their group: in a folder of photos
	// outside DCIM — under it a camera wrote them, as the DCF standard has
	// every camera do, and a date one lacks is not a doubt. Videos and raw
	// files say nothing: many cameras' videos carry no date read here, and
	// a raw file is a camera's.
	asked := map[string][]string{}
	var of int
	for _, folder := range order {
		underDCIM := folder == "DCIM" || strings.HasPrefix(folder, "DCIM/") || strings.Contains(folder, "/DCIM/") || strings.HasSuffix(folder, "/DCIM")
		if byFolder[folder].Kind != Photos || underDCIM || ofApp[folder] {
			continue
		}
		for _, p := range byFolder[folder].Paths {
			if !IsVideo(p) && !raw.Is(p) {
				asked[folder] = append(asked[folder], p)
				of++
			}
		}
	}
	groups := make([]Group, 0, len(order))
	var n int
	for _, folder := range order {
		g := byFolder[folder]
		// More than half of them with no camera's date: a camera writes
		// one in every photo.
		var undated int
		for _, p := range asked[folder] {
			n++
			emit.Emit(progress.Event{Stage: progress.Read, N: n, Of: of})
			if !dated(p) {
				undated++
			}
		}
		if len(asked[folder]) > 0 && undated*2 > len(asked[folder]) {
			g.Kind = Unsure
		}
		groups = append(groups, *g)
	}
	// What comes in first, then what is to decide, then what stays out.
	rank := map[GroupKind]int{Photos: 0, Unsure: 1, Project: 2, Previews: 3}
	slices.SortStableFunc(groups, func(a, b Group) int {
		if d := rank[a.Kind] - rank[b.Kind]; d != 0 {
			return d
		}
		return strings.Compare(a.Folder, b.Folder)
	})
	originals := apertureOriginals(f)
	for i, g := range groups {
		if g.Kind == Previews && g.Mark == Aperture {
			groups[i].only = map[string]bool{}
			for _, p := range g.Paths {
				if key, _ := apertureKey(f.Root, p); !originals[key] {
					groups[i].only[p] = true
				}
			}
		}
	}
	return groups, choice.check(groups)
}

// check says a folder the choice names that is no group of groups.
func (c *Choice) check(groups []Group) error {
	if c == nil {
		return nil
	}
	for _, name := range slices.Concat(c.In, c.Out) {
		if !slices.ContainsFunc(groups, func(g Group) bool { return g.Folder == name }) {
			return UnknownGroupError{Folder: name}
		}
	}
	return nil
}

// groupOf is the group of path, below root: the shallowest project or
// app's library around it, or else the folder it is in.
func groupOf(root, path string, markOf func(string) string) (folder string, kind GroupKind, mark string) {
	rel := relativeTo(root, path)
	parts := strings.Split(rel, "/")
	dirs := parts[:len(parts)-1]
	// The folder imported may be a project itself: all of it is.
	if m := markOf(root); m != "" {
		return ".", Project, m
	}
	// The folder imported may be an app's library itself: its own name
	// first, at ".".
	names := append([]string{filepath.Base(root)}, dirs...)
	for i, name := range names {
		at := cmp.Or(strings.Join(dirs[:i], "/"), ".")
		if app, ok := appleLibraries[filepath.Ext(name)]; ok {
			// Apple's apps keep the photos in originals (Masters before
			// 2015, and in iPhoto and Aperture); the rest are their
			// previews. iPhoto before 2009 wrote Originals.
			if i < len(dirs) && (strings.EqualFold(dirs[i], "originals") || dirs[i] == "Masters") {
				return path2(at, dirs[i]), Photos, ""
			}
			return at, Previews, app
		}
		if strings.HasSuffix(name, ".lrdata") {
			return at, Previews, "Lightroom"
		}
		if i == 0 {
			continue
		}
		if m := markOf(filepath.Join(root, filepath.FromSlash(at))); m != "" {
			return at, Project, m
		}
	}
	if len(dirs) == 0 {
		return ".", Photos, ""
	}
	return strings.Join(dirs, "/"), Photos, ""
}

// appleLibraries are the apps of Apple whose libraries keep the originals
// apart from their previews, by the extension of the library's folder.
var appleLibraries = map[string]string{".photoslibrary": "Apple Photos", ".photolibrary": "iPhoto", ".aplibrary": Aperture}

// path2 is folder/name, below the folder imported: name alone at its top.
func path2(folder, name string) string {
	if folder == "." {
		return name
	}
	return folder + "/" + name
}

// GroupIn is whether g comes in whole, by its kind and the choice.
func (c *Choice) GroupIn(g Group) bool {
	if c == nil {
		return g.Kind.In()
	}
	return (g.Kind.In() && !slices.Contains(c.Out, g.Folder)) || slices.Contains(c.In, g.Folder)
}

// leftOut are the groups whose files do not all come in, by their kind or
// as chosen, and how many of them stay out; in, which come in (chosen).
func leftOut(groups []Group, in map[string]bool) []OutGroup {
	var out []OutGroup
	for _, g := range groups {
		// Its files counted, not kept: the look's state carries it.
		files := 0
		for _, p := range g.Paths {
			if !in[p] {
				files++
			}
		}
		if files > 0 {
			g.Paths, g.only = nil, nil
			out = append(out, OutGroup{Group: g, Files: files})
		}
	}
	return out
}

// chosen is which of f's items come in, by path: the groups in whole, the
// photos picked, and the only copies of a group not chosen out.
func chosen(f Folder, groups []Group, choice *Choice) map[string]bool {
	in := map[string]bool{}
	picked := map[string]bool{}
	var out []string
	if choice != nil {
		for _, p := range choice.Pick {
			picked[p] = true
		}
		out = choice.Out
	}
	for _, g := range groups {
		whole := choice.GroupIn(g)
		own := !slices.Contains(out, g.Folder)
		for _, p := range g.Paths {
			if whole || picked[relativeTo(f.Root, p)] || own && g.only[p] {
				in[p] = true
			}
		}
	}
	return in
}

// sizeOfImage is the image at path's width and height in pixels, read from
// its header; nothing for a kind not read here.
func sizeOfImage(path string) (int, int) {
	file, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer file.Close()
	c, _, err := image.DecodeConfig(file)
	if err != nil {
		return 0, 0
	}
	return c.Width, c.Height
}

// appGroup is the group of path in an app's library, below root: an
// Aperture project (the library itself for what is in none: Masters by
// day would be hundreds), a Takeout's album or year folder.
func appGroup(root string, lib AppLibrary, path string) string {
	if lib.App == GoogleTakeout {
		return relativeTo(root, filepath.Dir(path))
	}
	if p := apertureProject(relativeTo(root, path)); p != "." {
		return p
	}
	return relativeTo(root, lib.Root)
}
