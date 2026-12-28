// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

//go:build linux

package localfiles

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syncshell/syncshell-tui/internal/conflicts"
)

const (
	copyOne = "sub/my plan.sync-conflict-20260908-123456-ABCDEFG.txt"
	copyTwo = "sub/my plan.sync-conflict-20260909-123456-ABCDEFG.txt"
)

// conflictOnDisk writes the files and returns them as the list has them.
func conflictOnDisk(t *testing.T, root string, files map[string]string) conflicts.Group {
	t.Helper()
	group := conflicts.Group{Path: "sub/my plan.txt"}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(files[name]), 0o640); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		file := conflicts.File{Path: name, Bytes: info.Size(), Modified: info.ModTime(), Available: true}
		if name == group.Path {
			group.Current = &file
		} else {
			group.Copies = append(group.Copies, file)
		}
	}
	return group
}

// contents has all files below a directory, or nil without it.
func contents(t *testing.T, root string) map[string]string {
	t.Helper()
	found := map[string]string{}
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			data, _ := os.ReadFile(path)
			name, _ := filepath.Rel(root, path)
			found[name] = string(data)
		}
		return nil
	})
	return found
}

func TestKeepLeavesOneVersionAndLosesNone(t *testing.T) {
	t.Parallel()
	files := map[string]string{"sub/my plan.txt": "current", copyOne: "first", copyTwo: "second"}
	for kept, want := range map[string][]string{
		"sub/my plan.txt": {"current", "first", "second"},
		copyOne:           {"first", "current", "second"},
		copyTwo:           {"second", "current", "first"},
	} {
		root, trash := t.TempDir(), filepath.Join(t.TempDir(), "Trash")
		group := conflictOnDisk(t, root, files)
		if err := Keep(root, root, trash, group, kept); err != nil {
			t.Fatalf("%s: %v", kept, err)
		}
		if left := contents(t, root); len(left) != 1 || left["sub/my plan.txt"] != want[0] {
			t.Errorf("%s: the folder has %q", kept, left)
		}
		gone := slices.Sorted(maps.Values(contents(t, filepath.Join(trash, "files"))))
		if !slices.Equal(gone, slices.Sorted(slices.Values(want[1:]))) {
			t.Errorf("%s: the trash has %q", kept, gone)
		}
		for name, info := range contents(t, filepath.Join(trash, "info")) {
			if !strings.HasPrefix(info, "[Trash Info]\nPath="+root+"/sub/my%20plan.sync-conflict-") || !strings.HasSuffix(name, ".trashinfo") {
				t.Errorf("%s: %s says %q", kept, name, info)
			}
		}
	}
}

func TestKeepTouchesNothingInDoubt(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(t *testing.T, root, trash string, group *conflicts.Group) string{
		"current changed": func(t *testing.T, root, _ string, _ *conflicts.Group) string {
			_ = os.WriteFile(filepath.Join(root, "sub/my plan.txt"), []byte("edited since"), 0o600)
			return copyOne
		},
		"copy changed": func(_ *testing.T, root, _ string, _ *conflicts.Group) string {
			_ = os.Chtimes(filepath.Join(root, copyTwo), time.Time{}, time.Unix(1, 0))
			return "sub/my plan.txt"
		},
		"copy is a link": func(_ *testing.T, root, _ string, _ *conflicts.Group) string {
			_ = os.Remove(filepath.Join(root, copyOne))
			_ = os.Symlink("/etc/passwd", filepath.Join(root, copyOne))
			return copyOne
		},
		"no trash": func(_ *testing.T, _, trash string, _ *conflicts.Group) string {
			_ = os.WriteFile(trash, nil, 0o600)
			return copyOne
		},
		"current missing": func(_ *testing.T, _, _ string, group *conflicts.Group) string {
			group.Current = nil
			return copyOne
		},
		"another file": func(*testing.T, string, string, *conflicts.Group) string { return "sub/other.txt" },
		"outside": func(_ *testing.T, _, _ string, group *conflicts.Group) string {
			group.Copies[0].Path = "../" + copyOne
			return "sub/my plan.txt"
		},
	} {
		root, trash := t.TempDir(), filepath.Join(t.TempDir(), "Trash")
		group := conflictOnDisk(t, root, map[string]string{"sub/my plan.txt": "current", copyOne: "first", copyTwo: "second"})
		kept := spoil(t, root, trash, &group)
		before := contents(t, root)
		if err := Keep(root, root, trash, group, kept); err == nil {
			t.Errorf("%s: went ahead", name)
		}
		if after := contents(t, root); !maps.Equal(before, after) || len(contents(t, filepath.Join(trash, "files"))) != 0 {
			t.Errorf("%s: %q became %q", name, before, after)
		}
	}
}

// A copy that came after the question is no part of the answer.
func TestKeepLeavesACopyThatNobodySaw(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	group := conflictOnDisk(t, root, map[string]string{"sub/my plan.txt": "current", copyOne: "first"})
	conflictOnDisk(t, root, map[string]string{copyTwo: "second"})
	if err := Keep(root, root, filepath.Join(t.TempDir(), "Trash"), group, copyOne); err != nil {
		t.Fatal(err)
	}
	if left := contents(t, root); len(left) != 2 || left["sub/my plan.txt"] != "first" || left[copyTwo] != "second" {
		t.Errorf("the folder has %q", left)
	}
}

func TestTrashKeepsFilesOfTheSameName(t *testing.T) {
	t.Parallel()
	root, trash := t.TempDir(), filepath.Join(t.TempDir(), "Trash")
	for _, text := range []string{"monday", "tuesday"} {
		group := conflictOnDisk(t, root, map[string]string{"sub/my plan.txt": "current", copyOne: text})
		if err := Keep(root, root, trash, group, "sub/my plan.txt"); err != nil {
			t.Fatal(err)
		}
	}
	if got := slices.Sorted(maps.Values(contents(t, filepath.Join(trash, "files")))); !slices.Equal(got, []string{"monday", "tuesday"}) {
		t.Errorf("the trash has %q", got)
	}
}

// The trash is often on another disk or subvolume than the folder.
func TestTrashOnAnotherDisk(t *testing.T) {
	t.Parallel()
	other, err := os.MkdirTemp("/dev/shm", "syncshell-tui-test-")
	if err != nil {
		t.Skip("no second file system here")
	}
	defer os.RemoveAll(other)
	root, trash := t.TempDir(), filepath.Join(other, "Trash")
	group := conflictOnDisk(t, root, map[string]string{"sub/my plan.txt": "current", copyOne: "first"})
	if err := Keep(root, root, trash, group, copyOne); err != nil {
		t.Fatal(err)
	}
	if left := contents(t, root); len(left) != 1 || left["sub/my plan.txt"] != "first" {
		t.Errorf("the folder has %q", left)
	}
	name := filepath.Join(trash, "files", filepath.Base(copyOne))
	about, err := os.Stat(name)
	if data, _ := os.ReadFile(name); err != nil || string(data) != "current" ||
		about.Mode().Perm() != 0o640 || !about.ModTime().Equal(group.Current.Modified) {
		t.Errorf("the trash has %q, %v, %v", data, about, err)
	}
}

// Syncthing would not notice a swap of two files with the same size and time, and
// the other devices would keep the version that went to the trash here.
func TestKeptVersionIsSeenByAScan(t *testing.T) {
	t.Parallel()
	long := time.Now().Add(-90 * 24 * time.Hour).Truncate(time.Second)
	for text, fresh := range map[string]bool{"same-size": true, "another size": false} {
		root := t.TempDir()
		conflictOnDisk(t, root, map[string]string{"sub/my plan.txt": "SAME-SIZE", copyOne: text})
		group := conflicts.Group{Path: "sub/my plan.txt"}
		for _, name := range []string{group.Path, copyOne} {
			if err := os.Chtimes(filepath.Join(root, name), long, long); err != nil {
				t.Fatal(err)
			}
		}
		group.Current = &conflicts.File{Path: group.Path, Bytes: 9, Modified: long}
		group.Copies = []conflicts.File{{Path: copyOne, Bytes: int64(len(text)), Modified: long}}
		if err := Keep(root, root, filepath.Join(t.TempDir(), "Trash"), group, copyOne); err != nil {
			t.Fatal(err)
		}
		about, err := os.Stat(filepath.Join(root, group.Path))
		if err != nil || about.ModTime().Equal(long) == fresh {
			t.Errorf("%s: the kept version is from %v, %v", text, about.ModTime(), err)
		}
	}
}
