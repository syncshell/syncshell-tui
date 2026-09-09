// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build linux

package localfiles

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/omarchy-QOL/syncshell-tui/internal/conflicts"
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
