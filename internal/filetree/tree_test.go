// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package filetree

import (
	"testing"
	"time"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// Without a visible disk a file that was only added here got the empty ring, and
// one that was deleted here a half full one.
func TestLocalChangesWithoutADisk(t *testing.T) {
	t.Parallel()
	const file = "FILE_INFO_TYPE_FILE"
	when := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	special := Exceptions{Complete: true, Changed: []syncthing.FileItem{
		{Name: "added.txt", Type: file, Size: 7, Modified: when}, {Name: "new", Type: directoryType, Modified: when},
		{Name: "new/inside.txt", Type: file, Size: 3}, {Name: "edited.txt", Type: file, Size: 9}, {Name: "gone.txt", Deleted: true},
	}}
	type look struct {
		here  Here
		state string
		dir   bool
		size  int64
	}
	for name, test := range map[string]struct {
		root    string
		entries []Entry
		want    map[string]look
	}{
		"another computer": {"", []Entry{{Name: "edited.txt", Size: 5}, {Name: "gone.txt", Size: 4}, {Name: "same.txt", Size: 1}}, map[string]look{
			"added.txt": {Another, "Locally Changed", false, 7}, "new": {Another, "Locally Changed", true, 0}, "edited.txt": {Another, "Locally Changed", false, 5},
			"gone.txt": {Nothing, "Locally Deleted", false, 4}, "same.txt": {Latest, "", false, 1},
		}},
		// The disk is newer than the lists: added.txt has just gone.
		"this computer": {"/data", []Entry{{Name: "edited.txt", Size: 9}, {Name: "new", Dir: true}, {Name: "same.txt", Size: 1}}, map[string]look{
			"added.txt": {Nothing, "Locally Changed", false, 0}, "new": {Another, "Locally Changed", true, 0}, "edited.txt": {Another, "Locally Changed", false, 9},
			"gone.txt": {Nothing, "Locally Deleted", false, 0}, "same.txt": {Latest, "", false, 1},
		}},
	} {
		listing := List(Folder{Root: test.root, Type: "receiveonly", State: "Local Additions"}, "", test.entries, special)
		if len(listing.Entries) != len(test.want) {
			t.Errorf("%s: %d entries", name, len(listing.Entries))
		}
		for _, entry := range listing.Entries {
			if got := (look{entry.Here, entry.State, entry.Dir, entry.Size}); got != test.want[entry.Name] {
				t.Errorf("%s, %s: %+v, want %+v", name, entry.Name, got, test.want[entry.Name])
			}
		}
	}
}

// A file that no connected device can send is no failure, and its directory
// does not count it as one.
func TestWaitingForADeviceIsNoFailure(t *testing.T) {
	t.Parallel()
	const gone = "syncing: no connected device has the required version of this file"
	found := Exceptions{
		Need: []syncthing.FileItem{{Name: "a.txt"}, {Name: "b.txt"}, {Name: "far/c.txt"}, {Name: "bad/d.txt"}, {Name: "bad/e.txt"}},
		Failed: []syncthing.FileItem{{Path: "a.txt", Error: gone}, {Path: "b.txt", Error: "permission denied"},
			{Path: "far/c.txt", Error: gone}, {Path: "bad/d.txt", Error: gone}, {Path: "bad/e.txt", Error: "permission denied"}},
	}
	want := map[string]struct {
		state string
		role  Role
	}{
		"a.txt": {"Waiting for a Device", Warning}, "b.txt": {"Failed: permission denied", Danger},
		"far": {"1 item out of sync", Warning}, "bad": {"1 item failed", Danger},
	}
	entries := List(Folder{Type: "sendreceive", State: "Failed Items"}, "", nil, found).Entries
	if len(entries) != len(want) {
		t.Errorf("%d rows, want %d", len(entries), len(want))
	}
	for _, entry := range entries {
		if entry.State != want[entry.Name].state || entry.Sync != want[entry.Name].role {
			t.Errorf("%s: %q in %d, want %+v", entry.Name, entry.State, entry.Sync, want[entry.Name])
		}
	}
}
