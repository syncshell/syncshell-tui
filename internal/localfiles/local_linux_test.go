// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

//go:build linux

package localfiles

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/syncshell/syncshell-tui/internal/conflicts"
)

func TestRestoreGuardsConflictRename(t *testing.T) {
	for _, scenario := range []string{"restore", "existing", "stale", "symlink", "escape", "unrelated"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			source := "notes.sync-conflict-20260908-123456-ABCDEFG.txt"
			sourcePath := filepath.Join(root, source)
			if err := os.WriteFile(sourcePath, []byte("keep this version"), 0o600); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(sourcePath)
			if err != nil {
				t.Fatal(err)
			}
			group := conflicts.Group{Path: "notes.txt"}
			file := conflicts.File{
				Path: source, Bytes: info.Size(), Modified: info.ModTime(), Available: true,
			}
			switch scenario {
			case "existing":
				if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("original"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "stale":
				file.Modified = time.Unix(1, 0)
			case "symlink":
				if err := os.Remove(sourcePath); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("/etc/passwd", sourcePath); err != nil {
					t.Fatal(err)
				}
			case "escape":
				file.Path = "../" + source
			case "unrelated":
				group.Path = "other.txt"
			}
			err = Restore(root, root, group, file)
			if scenario == "restore" {
				if err != nil {
					t.Fatal(err)
				}
				contents, readErr := os.ReadFile(filepath.Join(root, "notes.txt"))
				if readErr != nil || string(contents) != "keep this version" {
					t.Fatal("restore did not retain conflict contents")
				}
			} else if err == nil {
				t.Fatal("unsafe restore was accepted")
			}
			if scenario == "existing" {
				contents, _ := os.ReadFile(filepath.Join(root, "notes.txt"))
				if string(contents) != "original" {
					t.Fatal("existing original was replaced")
				}
			}
		})
	}
}

func TestRestoreRejectsIntermediateSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "redirect")); err != nil {
		t.Fatal(err)
	}
	if _, err := openDirectory(root, "redirect"); err == nil {
		t.Fatal("followed an intermediate symlink")
	}
}

// The file manager may be a process that already runs, so it must get a path
// that means the same there.
func TestOpenDirectoryPassesARealPath(t *testing.T) {
	root, bin := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(bin, "opened")
	script := "#!/bin/sh\nprintf '%s' \"$1\" > " + opened + "\n"
	if err := os.WriteFile(filepath.Join(bin, "xdg-open"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if err := OpenDirectory(context.Background(), "~/sub dir", root, "notes.txt"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(opened); string(got) != filepath.Join(root, "sub dir") {
		t.Errorf("opened %q, want the directory of the file", got)
	}
	for _, path := range []string{"link/passwd", "../notes.txt"} {
		_ = os.Remove(opened)
		if err := OpenDirectory(context.Background(), root, root, path); err == nil {
			t.Errorf("%s: opened something outside the folder", path)
		}
		if _, err := os.Stat(opened); err == nil {
			t.Errorf("%s: the file manager was called", path)
		}
	}
}

// What opens a file gets exactly this file, and never one that would run.
func TestOpenShowsFilesAndNeverStartsThem(t *testing.T) {
	root, bin := t.TempDir(), t.TempDir()
	for _, name := range []string{"notes.txt", "run.sh", "evil.desktop", "unknown.xyz", "sub/deep.txt"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Symlink("/etc", filepath.Join(root, "link")),
		os.Symlink("/etc/passwd", filepath.Join(root, "passwd.txt"))); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(bin, "opened")
	for name, script := range map[string]string{
		"gio":      "#!/bin/sh\ncase $2 in *.xyz) exit 1;; esac\nprintf 'file %s' \"$2\" > " + opened + "\n",
		"xdg-open": "#!/bin/sh\nprintf 'folder %s' \"$1\" > " + opened + "\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	for relative, want := range map[string]struct {
		opened string
		fails  bool
	}{
		"notes.txt":        {"file " + root + "/notes.txt", false},
		"run.sh":           {"file " + root + "/run.sh", false}, // as a text
		"sub/deep.txt":     {"file " + root + "/sub/deep.txt", false},
		"sub":              {"folder " + root + "/sub", false},
		"":                 {"folder " + root, false},
		"evil.desktop":     {"folder " + root, true},
		"unknown.xyz":      {"folder " + root, true},
		"passwd.txt":       {"", true},
		"link/passwd":      {"", true},
		"gone.txt":         {"", true},
		"../../etc/passwd": {"", true},
	} {
		_ = os.Remove(opened)
		err := Open(t.Context(), root, "/home/me", relative)
		if got, _ := os.ReadFile(opened); string(got) != want.opened || (err != nil) != want.fails {
			t.Errorf("%q: opened %q, error %v, want %q", relative, got, err, want.opened)
		}
	}
}
