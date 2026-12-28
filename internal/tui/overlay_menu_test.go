// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func pendingDevicesModel(ids ...string) Model {
	model := clientModel(&fakeClient{})
	model.activeTab = notificationsTab
	pending := map[string]syncthing.PendingDevice{}
	for _, id := range ids {
		pending[id] = syncthing.PendingDevice{Name: id}
	}
	model.snapshot = syncthing.Snapshot{PendingDevices: pending}
	return model
}

// chooseEntry selects the menu entry with label and presses Enter.
func chooseEntry(t *testing.T, model Model, label string) (Model, tea.Cmd) {
	t.Helper()
	menu := model.menu()
	if menu == nil {
		t.Fatal("no menu is open")
	}
	for index, entry := range menu.entries {
		if entry.label == label {
			menu.index = index
			return model.updateMenu(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
	}
	t.Fatalf("menu has no %q entry", label)
	return model, nil
}

func TestNoticeMenuRefusesWhenItsNoticeIsGone(t *testing.T) {
	t.Parallel()
	model := pendingDevicesModel("ALPHA", "BRAVO")
	model.noticeID = "device-BRAVO"
	model = model.openNoticeMenu()
	// A refresh drops BRAVO's request; the selection moves on to ALPHA.
	model.snapshot.PendingDevices = map[string]syncthing.PendingDevice{"ALPHA": {Name: "ALPHA"}}
	model.keepNoticeSelection()
	if model.noticeID != "device-ALPHA" {
		t.Fatalf("selection = %q, want the remaining request", model.noticeID)
	}
	model, command := chooseEntry(t, model, "Ignore")
	if command != nil {
		t.Fatal("the menu opened for BRAVO ignored another device")
	}
	if model.task != nil || model.feedback.role != roleWarning {
		t.Fatalf("task = %T, feedback = %+v", model.task, model.feedback)
	}
}

func TestNoticeMenuActsWhenItsNoticeRemains(t *testing.T) {
	t.Parallel()
	model := pendingDevicesModel("ALPHA", "BRAVO")
	model.noticeID = "device-BRAVO"
	model = model.openNoticeMenu()
	model.keepNoticeSelection()
	if _, command := chooseEntry(t, model, "Dismiss"); command == nil {
		t.Fatal("an unchanged selection was refused")
	}
}

func TestFolderMenuRefusesWhenItsFolderIsGone(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.snapshot = syncthing.Snapshot{Config: syncthing.Config{Folders: []syncthing.Folder{
		{ID: "docs", Label: "Docs"}, {ID: "music", Label: "Music"},
	}}}
	model.folderID = "music"
	model = model.openFolderMenu()
	model.snapshot.Config.Folders = model.snapshot.Config.Folders[:1]
	model.keepSelections()
	model, command := chooseEntry(t, model, "Remove folder")
	if command != nil || model.task != nil {
		t.Fatalf("the menu opened for Music acted on Docs: task %T", model.task)
	}
}

func TestConflictMenuRestoresTheCopyItNamedAfterAReorder(t *testing.T) {
	t.Parallel()
	model := conflictModel(conflictdomain.Group{ID: "notes", Root: "/data", Path: "notes.txt",
		Copies: []conflictdomain.File{conflictCopy("notes.one.txt"), conflictCopy("notes.two.txt")}})
	model, _ = chooseEntry(t, model.openConflictMenu(), "Rename a copy to notes.txt …")
	// A rescan lists the copies in another order while the menu is open.
	group := &model.conflicts.groups[0]
	group.Copies[0], group.Copies[1] = group.Copies[1], group.Copies[0]
	model.menu().index = 1
	model, _ = model.updateMenu(tea.KeyPressMsg{Code: tea.KeyEnter})
	confirm := model.confirm()
	if confirm == nil || confirm.path != "notes.two.txt" ||
		!strings.Contains(confirm.detail, "/data/notes.two.txt") {
		t.Fatalf("confirmation = %#v", confirm)
	}
}

func TestConflictMenuRefusesWhenItsConflictIsGone(t *testing.T) {
	t.Parallel()
	model := conflictModel(
		conflictdomain.Group{ID: "notes", Path: "notes.txt",
			Copies: []conflictdomain.File{conflictCopy("notes.one.txt")}},
		conflictdomain.Group{ID: "todo", Path: "todo.txt",
			Copies: []conflictdomain.File{conflictCopy("notes.one.txt")}},
	)
	model = model.openConflictMenu()
	model.conflicts.groups = model.conflicts.groups[1:]
	model.conflicts.selected = "todo"
	model, _ = chooseEntry(t, model, "Rename the copy to notes.txt")
	if model.task != nil || model.feedback.role != roleWarning {
		t.Fatalf("the menu for notes.txt acted on todo.txt: task %T", model.task)
	}
}

// Override and Revert overwrite files, so they are offered only where they
// undo a difference that is there now.
func TestFolderMenuOffersOverwritingOnlyWhereItApplies(t *testing.T) {
	t.Parallel()
	needs := syncthing.FolderStatus{State: "idle", NeedTotalItems: 1}
	changed := syncthing.FolderStatus{State: "idle", ReceiveOnlyTotalItems: 1}
	changedAndNeeds := syncthing.FolderStatus{State: "idle", ReceiveOnlyTotalItems: 1, NeedTotalItems: 1}
	busy := syncthing.FolderStatus{State: "syncing", ReceiveOnlyTotalItems: 1, NeedTotalItems: 1}
	for _, test := range []struct {
		folderType string
		status     syncthing.FolderStatus
		want       actionKind // 0: neither
	}{
		{"sendonly", needs, actionOverride},
		{"sendonly", syncthing.FolderStatus{State: "idle"}, 0},
		{"sendonly", busy, 0},
		{"sendreceive", needs, 0},
		{"sendreceive", changed, 0},
		{"receiveonly", changed, actionRevert},
		{"receiveonly", changedAndNeeds, actionRevert},
		{"receiveonly", needs, 0},
		{"receiveonly", busy, 0},
		{"receiveencrypted", changedAndNeeds, actionRevert},
		{"receiveencrypted", changed, actionRevert},
	} {
		m := slotModel()
		m.snapshot.Config.Folders[0].Type = test.folderType
		m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": test.status}
		var got actionKind
		for _, entry := range m.openFolderMenu().menu().entries {
			if entry.kind == actionOverride || entry.kind == actionRevert {
				got += entry.kind
			}
		}
		if got != test.want {
			t.Errorf("%s, %+v: offers %d, want %d", test.folderType, test.status, got, test.want)
		}
	}
}
