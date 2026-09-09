// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package conflicts

import (
	"context"
	"testing"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

func TestOriginalPath(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"a/report.sync-conflict-20260908-123456-ABCDEFG.tar.gz": "a/report.tar.gz",
		"notes.sync-conflict-20260908-123456-ABCDEFG":           "notes",
		"notes.txt": "",
		"a.sync-conflict-20260908-123456-ABCDEFG.sync-conflict-20260908-123456-ABCDEFG.txt": "",
	}
	for input, expected := range tests {
		if actual := OriginalPath(input); actual != expected {
			t.Errorf("OriginalPath(%q) = %q, want %q", input, actual, expected)
		}
	}
}

func FuzzOriginalPath(f *testing.F) {
	for _, value := range []string{
		"notes.txt",
		"notes.sync-conflict-20260908-123456-ABCDEFG.txt",
		"../escape.sync-conflict-20260908-123456-ABCDEFG",
		"\x00.sync-conflict-20260908-123456-ABCDEFG",
	} {
		f.Add(value)
	}
	f.Fuzz(func(t *testing.T, value string) {
		original := OriginalPath(value)
		if original != "" && OriginalPath(original) != "" {
			t.Fatalf("original still contains a valid conflict marker: %q", original)
		}
	})
}

func TestListGroupsConflictCopiesAndMissingOriginal(t *testing.T) {
	t.Parallel()
	client := &fakeClient{
		entries: []syncthing.BrowseEntry{{
			Name: "docs", Type: "FILE_INFO_TYPE_DIRECTORY",
			Children: []syncthing.BrowseEntry{{
				Name: "notes.sync-conflict-20260908-123456-ABCDEFG.txt",
				Type: "FILE_INFO_TYPE_FILE",
			}},
		}},
		files: map[string]syncthing.FileInfo{
			"docs/notes.sync-conflict-20260908-123456-ABCDEFG.txt": {
				Global: &syncthing.IndexFile{Type: "FILE_INFO_TYPE_FILE", Size: 12},
				Local:  &syncthing.IndexFile{Type: "FILE_INFO_TYPE_FILE", Size: 12},
			},
			"docs/notes.txt": {},
		},
	}
	result := List(context.Background(), client, []syncthing.Folder{{
		ID: "folder", Label: "Folder", Path: "/data",
	}})
	if len(result.Errors) != 0 || len(result.Groups) != 1 {
		t.Fatalf("result = %#v", result)
	}
	group := result.Groups[0]
	if group.Path != "docs/notes.txt" || group.Current != nil || len(group.Copies) != 1 ||
		!group.Copies[0].Available {
		t.Fatalf("group = %#v", group)
	}
}

type fakeClient struct {
	entries []syncthing.BrowseEntry
	files   map[string]syncthing.FileInfo
}

func (f *fakeClient) Browse(context.Context, string, string) ([]syncthing.BrowseEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) FileInfo(_ context.Context, _ string, path string) (syncthing.FileInfo, error) {
	return f.files[path], nil
}
