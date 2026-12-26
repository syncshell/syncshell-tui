// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestPauseCommandCapturesSelectedIdentity(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.link = linkOnline
	model.loading = false
	model.folderID = "alpha"
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "alpha"}, {ID: "beta"}}

	updated, command := model.updateKey(keyPress('p'))
	model = updated
	model.folderID = "beta"
	message := command().(operationMsg)
	if message.err != nil {
		t.Fatal(message.err)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.pausedFolders) != 1 || client.pausedFolders[0] != "alpha" {
		t.Fatalf("paused folders = %#v", client.pausedFolders)
	}
}

func TestScanSuccessDoesNotClaimSynchronization(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model.link = linkOnline
	model.folderID = "folder"
	folder := syncthing.Folder{ID: "folder", Devices: []syncthing.FolderDevice{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"}}}
	model.snapshot.Config.Folders = []syncthing.Folder{folder}
	model.snapshot.FolderStatus = map[string]syncthing.FolderStatus{
		"folder": {State: "idle", NeedTotalItems: 3},
	}
	updated, command := model.scanSelected()
	model = updated
	result := command().(operationMsg)
	updated, _ = model.updateOperation(result)
	model = updated
	if folderState(folder, model.snapshot.FolderStatus["folder"]) != "Out of Sync (3)" {
		t.Fatal("successful scan was presented as successful synchronization")
	}
}

// A-06: s on a paused folder did nothing and did not say why.
func TestScanOfAPausedFolderSaysWhy(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Folders[0].Paused = true
	m = sendAll(m, keyPress('s'))
	if m.operation != "" || !strings.Contains(m.feedback.text, "is paused") {
		t.Fatalf("operation %q, feedback %q", m.operation, m.feedback.text)
	}
}

func TestNavigationRemainsResponsiveDuringFolderMutation(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.updatedAt = time.Now()
	model.loading = false
	model.link = linkOnline
	model.folderID = "folder"
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "folder"}}
	updated, command := model.pauseSelected()
	model = updated
	if command == nil {
		t.Fatal("pause command did not start")
	}
	updated, _ = model.updateKey(keyPress('3'))
	model = updated
	if model.activeTab != notificationsTab || model.operation == "" {
		t.Fatal("tab navigation blocked while mutation was in flight")
	}
	result := command().(operationMsg)
	updated, _ = model.updateOperation(result)
	model = updated
	if model.activeTab != notificationsTab {
		t.Fatal("late mutation result redirected the active tab")
	}
}

// One write at a time: while a pause runs, p, s, a bulk pause and a restart
// from a notice wait and say why, and the pause's own result still shows.
func TestSecondWriteWaitsForTheFirst(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	if pausing == "" {
		t.Fatal("p did not start a pause")
	}
	for _, key := range []rune{'p', 's'} {
		m.feedback = footerNote{}
		if next, command := m.updateKey(keyPress(key)); command != nil || next.operation != pausing ||
			!strings.Contains(next.feedback.text, "still running") {
			t.Errorf("%c while %q runs: operation %q, feedback %q", key, pausing, next.operation, next.feedback.text)
		}
	}
	if next, command := m.pauseAllFolders(true); command != nil || next.operation != pausing {
		t.Fatalf("bulk write started beside %q", pausing)
	}
	if m = restartFromNotice(t, m); m.operation != pausing || m.task != nil {
		t.Fatalf("restart took the slot: operation %q, task %T", m.operation, m.task)
	}
	m = sendAll(m, operationMsg{generation: m.generation, name: pausing, err: errors.New("folder pause refused")})
	if m.err == nil || !strings.Contains(m.err.Error(), "refused") {
		t.Fatalf("pause failure was not shown: err %v", m.err)
	}
}

// C5: a failed change's error was wiped by the next background refresh,
// which now comes within seconds of any event.
func TestChangeErrorSurvivesARefreshUntilTheNextKey(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	m = sendAll(m, operationMsg{generation: m.generation, name: m.operation,
		err: errors.New("folder pause refused")})
	m, _ = m.startHydration()
	m = sendAll(m, hydrationMsg{generation: m.generation, id: m.hydrationID, snapshot: m.snapshot})
	if m.err == nil || !strings.Contains(m.footerView(120), "refused") {
		t.Fatalf("the error is gone after a refresh: err %v", m.err)
	}
	m = sendAll(m, keyPress('j'))
	if m.err != nil {
		t.Fatal("the error stays after the user moved on")
	}
}
