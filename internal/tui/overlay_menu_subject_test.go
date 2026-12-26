// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/localfiles"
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

func conflictCopy(name string) conflictdomain.File {
	return conflictdomain.File{Path: name, Name: name, Available: true}
}

func conflictModel(groups ...conflictdomain.Group) Model {
	model := New(context.Background(), &fakeClient{}, Options{})
	model.host = localfiles.Capabilities{Restore: true}
	model.activeTab = conflictsTab
	model.conflicts.groups = groups
	model.conflicts.selected = groups[0].ID
	return model
}

func TestConflictMenuRestoresTheCopyItNamedAfterAReorder(t *testing.T) {
	t.Parallel()
	model := conflictModel(conflictdomain.Group{ID: "notes", Root: "/data", Path: "notes.txt",
		Copies: []conflictdomain.File{conflictCopy("notes.one.txt"), conflictCopy("notes.two.txt")}})
	model = model.openConflictMenu()
	// A rescan lists the copies in another order while the menu is open.
	group := &model.conflicts.groups[0]
	group.Copies[0], group.Copies[1] = group.Copies[1], group.Copies[0]
	model, _ = chooseEntry(t, model, "Restore notes.one.txt")
	confirm := model.confirm()
	if confirm == nil || confirm.path != "notes.one.txt" ||
		!strings.Contains(confirm.detail, "/data/notes.one.txt") {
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
	model, _ = chooseEntry(t, model, "Restore notes.one.txt")
	if model.task != nil || model.feedback.role != roleWarning {
		t.Fatalf("the menu for notes.txt acted on todo.txt: task %T", model.task)
	}
}

func TestConfirmedRestoreKeepsItsCopyAfterARefresh(t *testing.T) {
	t.Parallel()
	notes := conflictdomain.Group{ID: "notes", Root: "/data", Path: "notes.txt",
		Copies: []conflictdomain.File{conflictCopy("notes.one.txt"), conflictCopy("notes.two.txt")}}
	other := conflictdomain.Group{ID: "todo", Root: "/data", Path: "todo.txt",
		Copies: []conflictdomain.File{conflictCopy("todo.one.txt")}}
	model := conflictModel(notes, other)
	model, _ = model.confirmConflictRestore("notes.one.txt")
	// Before y, a refresh moves the selection and reorders the copies.
	model.conflicts.selected = "todo"
	group := &model.conflicts.groups[0]
	group.Copies[0], group.Copies[1] = group.Copies[1], group.Copies[0]
	if _, index, ok := model.conflictCopy(model.confirm().target, model.confirm().path); !ok ||
		model.conflicts.groups[0].Copies[index].Path != "notes.one.txt" {
		t.Fatal("the confirmed copy was not found by its path")
	}
	model.conflicts.groups = model.conflicts.groups[1:]
	updated, command := model.updateConfirm(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if command != nil || updated.err == nil {
		t.Fatal("a restore went ahead although its conflict is gone")
	}
}

// What removes or overwrites something asks first and sends nothing by itself.
func TestDestructiveActionsAskFirst(t *testing.T) {
	t.Parallel()
	for _, kind := range []actionKind{
		actionRemoveFolder, actionRemoveDevice, actionOverride, actionRevert, actionRestart, actionShutdown,
	} {
		model := slotModel()
		model.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "REMOTE", Name: "laptop"}}
		model.deviceID = "REMOTE"
		asked, command := model.dispatchAction(actionEntry{kind: kind})
		if command != nil {
			t.Errorf("%s was sent without a question", confirmVerbs[kind])
		}
		if confirm := asked.confirm(); confirm == nil || confirm.kind != kind || confirm.busy {
			t.Errorf("%s does not ask: %+v", confirmVerbs[kind], confirm)
		}
		if refused := sendAll(asked, keyPress('n')); refused.task != nil || refused.operation != "" {
			t.Errorf("%s goes on after n", confirmVerbs[kind])
		}
	}
}
