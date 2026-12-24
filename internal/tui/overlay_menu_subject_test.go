// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func pendingDevicesModel(ids ...string) Model {
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.link = linkOnline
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
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.link = linkOnline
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
