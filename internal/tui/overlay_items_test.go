// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// The list kept its total from when it was opened, and paging stopped there:
// nine items showed as "1 total" with four of them out of reach.
func TestItemsTotalAndPagingFollowTheFolder(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.task = &itemsState{kind: syncthing.ItemsNeeded, folderIDs: []string{"docs"}, page: 1, perPage: 5, requestID: 1}
	m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {NeedTotalItems: 9}}
	m, _ = m.updateItems(itemsMsg{generation: m.generation, requestID: 1,
		page: syncthing.ItemPage{Rest: make([]syncthing.FileItem, 5)}})
	if view := ansi.Strip(m.itemsView()); !strings.Contains(view, "Page 1 | 9 total") {
		t.Errorf("view:\n%s", view)
	}
	if m, _ = m.updateItemsKey(keyPress('l')); m.items().page != 2 {
		t.Error("a full page offered no next one")
	}
	m.items().loading, m.items().items = false, m.items().items[:4]
	if m, _ = m.updateItemsKey(keyPress('l')); m.items().page != 2 {
		t.Error("paging went past the last page")
	}
}

// A deleted file was listed as "0 B", like an empty one, right before
// "Revert local changes" or "Override remote changes".
func TestDeletedItemsSayDeleted(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.task = &itemsState{kind: syncthing.ItemsLocalChanges, folderIDs: []string{"docs"}, page: 1, perPage: 5}
	var page syncthing.ItemPage
	if err := json.Unmarshal([]byte(`{"files":[{"name":"report-2.txt","size":0,"deleted":true}]}`), &page); err != nil {
		t.Fatal(err)
	}
	m.items().items = page.Items(syncthing.ItemsLocalChanges)
	if view := m.itemsView(); !strings.Contains(view, "Locally Deleted") || strings.Contains(view, "0 B") {
		t.Fatalf("view:\n%s", view)
	}
}

func TestItemsSayWhatIsWithThem(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		kind       syncthing.ItemKind
		folderType string
		page       string
		word, rest string
		role       statusRole
	}{
		{syncthing.ItemsNeeded, "", `{"progress":[{"name":"a","size":2}]}`, "Syncing", " | 2 B", roleWarning},
		{syncthing.ItemsNeeded, "", `{"queued":[{"name":"a","size":2}]}`, "Queued", " | 2 B", roleWarning},
		{syncthing.ItemsNeeded, "", `{"rest":[{"name":"a","size":2}]}`, "Out of Sync", " | 2 B", roleWarning},
		{syncthing.ItemsNeeded, "", `{"rest":[{"name":"a","deleted":true}]}`, "Deleted Elsewhere", "", roleWarning},
		{syncthing.ItemsLocalChanges, "receiveonly", `{"files":[{"name":"a","size":2}]}`, "Locally Changed", " | 2 B", roleWarning},
		{syncthing.ItemsLocalChanges, "receiveencrypted", `{"files":[{"name":"a","size":2}]}`, "Unexpected Item", " | 2 B", roleWarning},
		{syncthing.ItemsFailed, "", `{"errors":[{"path":"a","error":"no space"}]}`, "no space", "", roleDanger},
		{syncthing.ItemsRemoteNeeded, "", `{"files":[{"name":"a","size":2}]}`, "2 B", "", roleMuted},
	} {
		m := coloredModel()
		m.width, m.height = 120, 36
		m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Type: test.folderType}}
		var page syncthing.ItemPage
		if err := json.Unmarshal([]byte(test.page), &page); err != nil {
			t.Fatal(err)
		}
		m.task = &itemsState{kind: test.kind, folderIDs: []string{"docs"}, page: 1, perPage: 5,
			selected: 1, items: page.Items(test.kind)}
		if want := "  a  " + m.roleStyle(test.role).Render(test.word) + test.rest; !strings.Contains(m.itemsView(), want+"\n") {
			t.Errorf("%s %s: no %q in\n%q", test.kind, test.page, want, m.itemsView())
		}
	}
}
