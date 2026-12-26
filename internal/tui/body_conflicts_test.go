// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/localfiles"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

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

// Before the first load no folders are known; the conflicts tab opened then
// said "No sync conflicts found" for good.
func TestConflictsTabWaitsForTheFirstLoad(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), &fakeClient{}, Options{})
	if m, _ = m.updateKey(keyPress('2')); m.activeTab != overviewTab || m.conflicts.loading {
		t.Fatalf("tab %d, conflicts loading %v", m.activeTab, m.conflicts.loading)
	}
	m.updatedAt = time.Now()
	if m, _ = m.updateKey(keyPress('2')); m.activeTab != conflictsTab || !m.conflicts.loading {
		t.Fatalf("after the first load: tab %d, conflicts loading %v", m.activeTab, m.conflicts.loading)
	}
}

func TestLeavingConflictTabCancelsTabWork(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.updatedAt = time.Now()
	model.loading = false
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "folder"}}
	updated, command := model.selectTab(conflictsTab)
	model = updated
	if command == nil || model.viewCtx == nil || !model.conflicts.loading {
		t.Fatal("entering conflict tab did not start cancellable work")
	}
	requestID := model.conflicts.requestID
	viewCtx := model.viewCtx
	updated, _ = model.selectTab(overviewTab)
	model = updated
	if viewCtx.Err() == nil || model.conflicts.loading ||
		model.conflicts.requestID == requestID {
		t.Fatal("leaving conflict tab did not cancel and invalidate its work")
	}
}

// A folder that could not be searched, such as a paused one, was passed over
// in silence: "No sync conflicts found", although its conflict was still there.
func TestUncheckedFoldersAreNamed(t *testing.T) {
	t.Parallel()
	for want, folders := range map[string][]syncthing.Folder{
		"Not checked: alpha: paused":                         {{ID: "alpha", Paused: true}},
		"2 folders not checked: alpha: paused, beta: paused": {{ID: "beta", Paused: true}, {ID: "alpha", Paused: true}},
	} {
		m := slotModel()
		m.conflicts.requestID, m.conflicts.loading = 1, true
		m, _ = m.updateConflicts(conflictsMsg{generation: m.generation, requestID: 1,
			result: conflictdomain.List(context.Background(), &fakeClient{}, folders)})
		if view := ansi.Strip(m.conflictMasterView(80, 10)); !strings.Contains(view, want) ||
			strings.Contains(view, "conflicts found") {
			t.Errorf("view:\n%s", view)
		}
	}
}

func TestConflictRestoreRequiresExactPathConfirmation(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.host = localfiles.Capabilities{Restore: true}
	model.conflicts.groups = []conflictdomain.Group{{
		ID: "group", FolderID: "folder", Root: "/data", Path: "notes.txt",
		Copies: []conflictdomain.File{{
			Path: "notes.sync-conflict-copy.txt", Available: true,
		}},
	}}
	model.conflicts.selected = "group"
	model, command := model.dispatchAction(actionEntry{
		kind: actionRestoreConflict, target: "notes.sync-conflict-copy.txt"})
	if command != nil || model.confirm() == nil ||
		!strings.Contains(model.confirm().detail, "/data/notes.txt") {
		t.Fatalf("restore confirmation = %#v", model.confirm())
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

// A restore answers wherever the user is by then: its failure was lost after a
// change of tabs and later reported as "Conflict copy restored".
func TestConflictRestoreReportsItsOwnResult(t *testing.T) {
	t.Parallel()
	group := conflictdomain.Group{ID: "docs/a", FolderID: "docs", Path: "a.txt",
		Copies: []conflictdomain.File{{Path: "a.copy.txt", Available: true}}}
	other := conflictdomain.Group{ID: "other/b", FolderID: "other", Path: "b.txt"}
	start := slotModel()
	start.activeTab, start.host.Restore = conflictsTab, true
	start.setConflicts(conflictdomain.Result{Groups: []conflictdomain.Group{group, other}})
	start, command := start.restoreConflictAction(group.ID, "a.copy.txt")
	if command == nil || start.operation == "" {
		t.Fatal("the restore does not hold the write slot")
	}
	if second, again := start.restoreConflictAction(group.ID, "a.copy.txt"); again != nil || !strings.Contains(second.feedback.text, "still running") {
		t.Fatal("a second restore started beside the first")
	}
	left, _ := start.selectTab(overviewTab)

	failed := sendAll(left, conflictRestoredMsg{generation: left.generation, err: errors.New("folder path changed")})
	if failed.err == nil || failed.operation != "" {
		t.Fatalf("the failure was lost: err %v, operation %q", failed.err, failed.operation)
	}
	failed = sendAll(failed, conflictsMsg{generation: failed.generation, requestID: failed.conflicts.requestID})
	if strings.Contains(failed.feedback.text, "restored") {
		t.Fatalf("a failed restore is reported as %q", failed.feedback.text)
	}

	done := sendAll(left, conflictRestoredMsg{generation: left.generation, result: conflictdomain.Result{Groups: []conflictdomain.Group{other}}})
	if done.feedback.text != "Conflict copy restored" || len(done.conflicts.groups) != 1 || done.operation != "" {
		t.Fatalf("after the restore: %q, %d conflicts, operation %q", done.feedback.text, len(done.conflicts.groups), done.operation)
	}
}
