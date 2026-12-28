// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

// Package filetree tells the sync state of files and directories, in the words
// that all Syncshell programs share.
//
// Syncthing has no call for the files of one directory. It lists what is not in
// sync for a whole folder; everything else is up to date, if the folder is
// compared at all.
package filetree

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// Role is the meaning of a color.
type Role uint8

// Muted is for what Syncthing does not compare.
const (
	Muted Role = iota
	Success
	Warning
	Danger
)

// Here is what this device has of an item, compared with the latest version.
type Here uint8

// Another is also a directory that lacks something.
const (
	Nothing Here = iota
	Latest
	Another
)

// Limits keep one directory and one list readable and quick.
const (
	EntryLimit = 1000
	ListLimit  = 2000
)

// Entry is one row of the tree.
type Entry struct {
	Name     string
	Dir      bool
	Size     int64
	Modified time.Time // zero if not known
	Here     Here
	Sync     Role
	State    string // empty if there is nothing to say
	Role     Role   // of State
	Help     string // what all of this means
}

// Listing is one directory. Note says what it cannot tell.
type Listing struct {
	Entries []Entry
	More    int // entries that are left out
	Note    string
}

// Folder is what a listing needs to know of the folder.
type Folder struct {
	Root      string   // on this disk; empty if the disk cannot be seen
	Type      string   // as in the configuration
	State     string   // the word for the folder's state
	Patterns  Patterns // of its .stignore
	Unscanned bool     // nothing is known about its files
}

// Exceptions are the items of a folder that are not in sync.
type Exceptions struct {
	Need     []syncthing.FileItem
	Loading  int // so many of Need, from the start, are being downloaded
	Queued   int // and so many are next
	Changed  []syncthing.FileItem
	Failed   []syncthing.FileItem
	Complete bool // false if a list was too long to read as a whole
}

// Internal tells whether Syncthing keeps this name for itself.
func Internal(name string) bool {
	return name == ".stfolder" || name == ".stignore" || name == ".stversions" ||
		strings.HasPrefix(name, ".syncthing.") || strings.HasPrefix(name, "~syncthing~")
}

// Compared tells whether Syncthing compares the files of a folder in this
// state. If not, note says why.
func Compared(state string) (compared bool, note string) {
	switch state {
	case "Paused":
		return false, "This folder is paused. Only what is on this computer is shown."
	case "Stopped":
		return false, "This folder has stopped. Only what is on this computer is shown."
	case "Unshared":
		return false, "This folder is not shared with another device."
	case "Unknown", "Loading":
		return false, ""
	}
	return true, ""
}

// ReadDirectory reads one directory of this disk.
func ReadDirectory(root, directory string) ([]Entry, error) {
	within := filepath.FromSlash(cmp.Or(directory, "."))
	if !filepath.IsLocal(within) {
		return nil, errors.New("this path is outside the folder")
	}
	found, err := os.ReadDir(filepath.Join(root, within))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("this directory cannot be read")
	}
	entries := make([]Entry, 0, len(found))
	for _, one := range found {
		if Internal(one.Name()) {
			continue
		}
		entry := Entry{Name: one.Name(), Dir: one.IsDir()}
		if about, err := one.Info(); err == nil {
			entry.Modified = about.ModTime()
			if !entry.Dir {
				entry.Size = about.Size()
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// FromIndex turns what Syncthing knows of a directory into entries, for a disk
// that cannot be seen.
func FromIndex(found []syncthing.BrowseEntry) []Entry {
	entries := make([]Entry, 0, len(found))
	for _, one := range found {
		if !Internal(one.Name) {
			directory := one.Type == directoryType
			entry := Entry{Name: one.Name, Dir: directory, Modified: one.Modified}
			if !directory {
				entry.Size = one.Size
			}
			entries = append(entries, entry)
		}
	}
	return entries
}

const directoryType = "FILE_INFO_TYPE_DIRECTORY"

// List gives the entries of one directory their states and adds what is not on
// this device.
func List(folder Folder, directory string, entries []Entry, special Exceptions) Listing {
	compared, note := Compared(folder.State)
	usual := Entry{Here: Latest, Sync: Success,
		Help: "This computer has the latest version,\nas of the last scan."}
	if folder.State == "Scanning" || folder.State == "Waiting to Scan" {
		usual.Help += "\nLooking for newer changes now."
	}
	if !compared || folder.Unscanned {
		usual.Sync, usual.Help = Muted, Meaning(folder.State)
		if folder.Unscanned {
			usual.Help = "Not scanned yet: nothing is known about its files."
		}
		special = Exceptions{}
	} else if !special.Complete {
		note = "Very much is out of sync. Not every file below is marked yet."
		usual.Sync, usual.Help = Muted, note
	}
	rows := make(map[string]*Entry, len(entries))
	for _, entry := range entries {
		row := entry
		row.Here, row.Sync, row.Help = usual.Here, usual.Sync, usual.Help
		if folder.Patterns.Ignore(path.Join(directory, row.Name)) {
			row.Sync = Muted
			row.say("Ignored", Muted)
		} else if conflicts.OriginalPath(row.Name) != "" {
			row.say("Conflict Copy", Warning) // for Syncthing a file like all others
		}
		rows[row.Name] = &row
	}
	special.mark(rows, directory, folder)

	listing := Listing{Note: note, Entries: make([]Entry, 0, len(rows))}
	for _, row := range rows {
		listing.Entries = append(listing.Entries, *row)
	}
	slices.SortFunc(listing.Entries, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	})
	if listing.More = max(0, len(listing.Entries)-EntryLimit); listing.More > 0 {
		listing.Entries = listing.Entries[:EntryLimit]
	}
	return listing
}

func (e *Entry) say(state string, role Role) { e.State, e.Role, e.Help = state, role, Meaning(state) }

// mark puts the exceptions into the rows of one directory, and adds rows for
// what is not on this device. What is further down counts for its directory.
// A file can be in several lists: failed wins, then out of sync, then changed.
func (x Exceptions) mark(rows map[string]*Entry, directory string, folder Folder) {
	failed, waiting := make(map[string]bool, len(x.Failed)), map[string]bool{}
	for _, one := range x.Failed {
		if syncthing.WaitsForDevice(one.Error) {
			waiting[one.Path] = true
		} else {
			failed[one.Path] = true
		}
	}
	needed := make(map[string]bool, len(x.Need))
	below := map[string]*trouble{}
	// row returns the row of a path. If the path is further down, it returns
	// nil and what to count it in; for one elsewhere, both are nil.
	row := func(name string) (*Entry, *trouble) {
		rest, ok := name, true
		if directory != "" {
			if rest, ok = strings.CutPrefix(name, directory+"/"); !ok {
				return nil, nil
			}
		}
		first, _, isBelow := strings.Cut(rest, "/")
		if rows[first] == nil {
			rows[first] = &Entry{Name: first, Dir: isBelow, Sync: Warning}
		}
		if !isBelow {
			return rows[first], nil
		}
		if below[first] == nil {
			below[first] = &trouble{}
		}
		return nil, below[first]
	}
	for at, file := range x.Need {
		needed[file.Name] = true
		one, inside := row(file.Name)
		if inside != nil && !failed[file.Name] {
			inside.behind++
		}
		if one == nil {
			continue
		}
		one.need(file, folder.Root != "")
		if at < x.Loading {
			one.State = "Syncing"
			one.Help += "\nIt is being downloaded now."
		} else if at < x.Loading+x.Queued {
			one.State = "Queued"
			one.Help += "\nIt is queued to be downloaded next."
		} else if waiting[file.Name] {
			one.State = "Waiting for a Device"
			one.Help += "\nNo connected device has it."
		} else if folder.Type == "sendonly" {
			one.Help += "\n" + notTaken
		}
	}
	for _, file := range x.Changed {
		if needed[file.Name] {
			continue // changed here and then elsewhere: the cluster wins
		}
		one, inside := row(file.Name)
		if inside != nil && !failed[file.Name] {
			inside.changed++
		}
		if one == nil {
			continue
		}
		one.Sync = Warning
		switch {
		case folder.Type == "receiveencrypted":
			one.say("Unexpected Item", Warning)
		case file.Deleted:
			one.say("Locally Deleted", Warning)
		default:
			one.say("Locally Changed", Warning)
		}
		one.changed(file, folder.Root != "")
	}
	for _, file := range x.Failed {
		if !failed[file.Path] {
			continue // it only waits, and is in the list of needed ones
		}
		one, inside := row(file.Path)
		if inside != nil {
			inside.failed++
		}
		if one != nil {
			one.Sync, one.State, one.Role = Danger, "Failed: "+file.Error, Danger
			one.Help = "It could not be synchronized:\n" + file.Error
		}
	}
	for name, inside := range below {
		one := rows[name]
		if one.State != "" && one.State != "Ignored" && one.State != "Conflict Copy" {
			continue // it has a state of its own
		}
		one.State, one.Role = inside.state()
		one.Sync, one.Help = one.Role, inside.help()
		if one.Here == Latest {
			one.Here = Another
		}
	}
}

// changed says where an item is that was changed here. A disk that can be seen
// knows it best. Without one the list has to tell: Syncthing's list of all files
// lacks what was only added here, and still has what was deleted here.
func (e *Entry) changed(file syncthing.FileItem, diskSeen bool) {
	switch {
	case diskSeen && e.Here == Nothing:
	case !diskSeen && file.Deleted:
		e.Here = Nothing
	case e.Here == Nothing:
		e.Here = Another
		e.describe(file)
	default:
		e.Here = Another
	}
}

// describe fills in what only the list of exceptions knows.
func (e *Entry) describe(file syncthing.FileItem) {
	e.Dir, e.Modified = file.Type == directoryType, file.Modified
	if !e.Dir {
		e.Size = file.Size
	}
}

// need marks one item that the cluster has in another version.
func (e *Entry) need(file syncthing.FileItem, diskSeen bool) {
	e.Sync = Warning
	missing := e.Here == Nothing
	if missing && !file.Deleted {
		e.describe(file)
	}
	switch {
	case file.Deleted:
		e.Here = Another
		e.say("Deleted Elsewhere", Warning)
	case !diskSeen:
		e.Here = Another
		e.say("Out of Sync", Warning)
		e.Help = "The latest version is not on this device.\nWhether it has an older one cannot be seen from here."
	case missing:
		e.say("Not Here Yet", Warning)
	default:
		e.Here = Another
		e.say("Newer Elsewhere", Warning)
	}
}

// trouble counts what is wrong below a directory.
type trouble struct{ failed, behind, changed int }

func (t trouble) state() (string, Role) {
	switch {
	case t.failed > 0:
		return items(t.failed) + " failed", Danger
	case t.behind > 0:
		return items(t.behind) + " out of sync", Warning
	}
	return items(t.changed) + " changed only here", Warning
}

func (t trouble) help() string {
	var lines []string
	for _, one := range []struct {
		name  string
		count int
	}{{"Failed", t.failed}, {"Out of sync", t.behind}, {"Changed only here", t.changed}} {
		if one.count > 0 {
			lines = append(lines, one.name+": "+items(one.count))
		}
	}
	return strings.Join(append(lines, "Open this directory to see where."), "\n")
}

func items(count int) string {
	if count == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", count)
}
