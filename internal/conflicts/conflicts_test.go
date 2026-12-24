// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package conflicts

import (
	"context"
	"testing"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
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
	local   []syncthing.FileItem
}

func (f *fakeClient) FolderItems(_ context.Context, _ syncthing.ItemKind, _, _ string, page, _ int) (syncthing.ItemPage, error) {
	if page > 1 {
		return syncthing.ItemPage{}, nil
	}
	return syncthing.ItemPage{Files: f.local}, nil
}

func (f *fakeClient) Browse(context.Context, string, string) ([]syncthing.BrowseEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) FileInfo(_ context.Context, _ string, path string) (syncthing.FileInfo, error) {
	return f.files[path], nil
}

// C-22: in a receive-only folder the conflict copy holds this device's own
// edit; it is a local change that the global index does not list.
func TestReceiveOnlyConflictCopyIsListed(t *testing.T) {
	t.Parallel()
	copyName := "report-2.sync-conflict-20261224-133312-QFVEUUO.txt"
	file := &syncthing.IndexFile{Name: "x", Type: "FILE_INFO_TYPE_FILE", Size: 5}
	// Syncthing marks a receive-only local change invalid, local and global.
	changed := &syncthing.IndexFile{Name: "x", Type: "FILE_INFO_TYPE_FILE", Size: 5, Invalid: true}
	client := &fakeClient{
		entries: []syncthing.BrowseEntry{{Name: "report-2.txt", Type: "FILE_INFO_TYPE_FILE"}},
		files: map[string]syncthing.FileInfo{
			copyName:       {Local: changed, Global: changed},
			"report-2.txt": {Local: file, Global: file},
		},
		local: []syncthing.FileItem{{Name: copyName}},
	}
	result := List(context.Background(), client, []syncthing.Folder{{ID: "docs", Type: "receiveonly"}})
	if len(result.Groups) != 1 || len(result.Groups[0].Copies) != 1 || !result.Groups[0].Copies[0].Available {
		t.Fatalf("result %#v", result)
	}
}
