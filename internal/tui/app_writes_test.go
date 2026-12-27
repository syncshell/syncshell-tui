// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// A write goes to what was selected when the key was pressed, whatever is
// selected once it runs.
func TestKeysWriteToTheSelectedItem(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		key    rune
		focus  int
		paused bool
		want   string
	}{
		{'p', foldersFocus, false, "pause folder/docs true"},
		{'p', foldersFocus, true, "pause folder/docs false"},
		{'p', devicesFocus, false, "pause device/REMOTE true"},
		{'p', devicesFocus, true, "pause device/REMOTE false"},
		{'s', foldersFocus, false, "scan docs"},
	} {
		client := &fakeClient{}
		m := slotModel()
		m.client, m.focus, m.deviceID = client, test.focus, "REMOTE"
		m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Paused: test.paused}, {ID: "other"}}
		m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "REMOTE", Paused: test.paused}, {DeviceID: "OTHER"}}
		m, command := m.updateKey(keyPress(test.key))
		m.folderID, m.deviceID = "other", "OTHER"
		if command == nil {
			t.Errorf("%q: nothing started", test.want)
		} else if command(); !slices.Equal(client.writes, []string{test.want}) {
			t.Errorf("written: %q, want %q", client.writes, test.want)
		}
	}
}

// The s key on a paused folder did nothing and did not say why.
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

// A failed change's error was wiped by the next background refresh,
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

func TestBulkChangeNamesWhatFailed(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.operation = "enabling filesystem watchers"
	answer := bulkMsg{generation: m.generation, name: m.operation, done: footerNote{text: "Filesystem watchers enabled"}}
	if done := sendAll(m, answer); done.operation != "" || done.feedback.text != "Filesystem watchers enabled" {
		t.Errorf("operation %q, note %q", done.operation, done.feedback.text)
	}
	answer.failures = syncthing.BulkFailures{"photos": "timeout", "docs": "refused"}
	if partly := sendAll(m, answer); partly.operation != "" || partly.feedback.role != roleDanger ||
		partly.feedback.text != "Partial failure: docs: refused; photos: timeout" {
		t.Errorf("operation %q, note %q", partly.operation, partly.feedback.text)
	}
}

// Syncthing cannot pause itself, so p there stands for all folders.
func TestPauseOfThisDevicePausesAllFolders(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		paused []bool
		want   string
	}{
		"running":     {[]bool{false, false}, "pausing all folders"},
		"one running": {[]bool{true, false}, "pausing all folders"},
		"all paused":  {[]bool{true, true}, "resuming all folders"},
		"no folders":  {nil, ""},
	} {
		m := slotModel()
		m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL", Name: "here"}}
		m.focus, m.deviceID = devicesFocus, "LOCAL"
		m.snapshot.Config.Folders = nil
		for index, paused := range test.paused {
			m.snapshot.Config.Folders = append(m.snapshot.Config.Folders,
				syncthing.Folder{ID: fmt.Sprint(index), Paused: paused})
		}
		if m = sendAll(m, keyPress('p')); m.operation != test.want {
			t.Errorf("%s: operation %q, want %q", name, m.operation, test.want)
		}
		if test.paused == nil && !strings.Contains(screen(m), "no folders to pause") {
			t.Errorf("%s: nothing said:\n%s", name, screen(m))
		}
	}
}

func TestPauseSaysHowToUndoIt(t *testing.T) {
	t.Parallel()
	m, pause := slotModel().pauseSelected()
	if m = sendAll(m, pause()); m.feedback.role != roleWarning || !strings.Contains(screen(m), "docs paused; press p again to resume") {
		t.Errorf("after the pause:\n%s", screen(m))
	}
}

func TestPauseAllSaysHowItEnded(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		failure error
		want    string
		role    statusRole
	}{
		"done":    {nil, "All folders paused; ctrl+p can resume them", roleWarning},
		"refused": {errors.New("no space left"), "no space left · pausing all folders failed", roleDanger},
	} {
		m, pause := slotModel().pauseAllFolders(true)
		result := pause().(operationMsg)
		result.err = test.failure
		if m = sendAll(m, result); m.operation != "" || m.feedback.role != test.role || !strings.Contains(screen(m), test.want) {
			t.Errorf("%s: operation %q, screen:\n%s", name, m.operation, screen(m))
		}
	}
}
