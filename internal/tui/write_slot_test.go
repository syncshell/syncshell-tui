// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// slotModel is online with one folder and a pending "Restart needed" notice.
func slotModel() Model {
	m := New(context.Background(), &fakeClient{}, Options{})
	m.loading = false
	m.link = linkOnline
	m.updatedAt = time.Now()
	m.width, m.height = 120, 36
	m.snapshot.System.MyID = "LOCAL"
	m.snapshot.System.StartTime = time.Now().Add(-time.Hour).Round(time.Second)
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "docs"}}
	m.folderID = "docs"
	m.snapshot.RestartRequired = true
	return m
}

func sendAll(m Model, messages ...tea.Msg) Model {
	for _, message := range messages {
		next, _ := m.Update(message)
		m = next.(Model)
	}
	return m
}

// restartFromNotice opens the "Restart needed" notice, picks Restart and
// presses y.
func restartFromNotice(t *testing.T, m Model) Model {
	t.Helper()
	m.activeTab = notificationsTab
	m.noticeID = "restart"
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m = sendAll(m, enter)
	if m.menu() == nil {
		t.Fatalf("notice menu did not open: task %#v", m.task)
	}
	m = sendAll(m, enter)
	if m.confirm() == nil {
		t.Fatalf("restart confirm did not open: task %#v", m.task)
	}
	return sendAll(m, keyPress('y'))
}

// O2: a write from a notice while a pause runs took the slot, and the pause's
// result was then dropped unseen.
func TestNoticeWriteIsRefusedWhilePauseRuns(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	if pausing == "" {
		t.Fatal("p did not start a pause")
	}
	m = restartFromNotice(t, m)
	if m.operation != pausing || m.task != nil {
		t.Fatalf("restart took the slot: operation %q, task %T", m.operation, m.task)
	}
	if !strings.Contains(m.feedback.text, "still running") {
		t.Fatalf("the refusal was not shown: %q", m.feedback.text)
	}
	m = sendAll(m, operationMsg{generation: m.generation, name: pausing,
		err: errors.New("folder pause refused")})
	if m.err == nil || !strings.Contains(m.err.Error(), "refused") {
		t.Fatalf("pause failure was not shown: err %v", m.err)
	}
}

// O2, bulk: "Pause all" started while a pause ran, two writes at once.
func TestBulkWriteIsRefusedWhilePauseRuns(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	m, command := m.pauseAllFolders(true)
	if command != nil || m.operation != pausing {
		t.Fatalf("bulk write started beside %q: operation %q", pausing, m.operation)
	}
}

// O1: a second restart while the first is awaited left a busy confirm that
// no result could close.
func TestSecondRestartIsRefusedWhileTheFirstIsAwaited(t *testing.T) {
	t.Parallel()
	m := restartFromNotice(t, slotModel())
	m = sendAll(m, operationMsg{generation: m.generation, name: "confirm restart",
		success: "restart requested", lifecycle: "restart"})
	if m.restart == nil {
		t.Fatal("the first restart is not awaited")
	}
	m = restartFromNotice(t, m)
	if m.confirm() != nil {
		t.Fatalf("a second restart confirm stays open: %#v", m.confirm())
	}
	m.restart.deadline = time.Now().Add(-time.Second)
	m.expireRestart()
	if m.task != nil || m.operation != "" {
		t.Fatalf("after the wait ran out: task %T, operation %q", m.task, m.operation)
	}
}

// savingEditorModel has an editor with unsaved changes whose save is running.
func savingEditorModel(discardAsked bool) Model {
	m := New(context.Background(), &fakeClient{}, Options{})
	m.task = &editorState{saving: true, discardConfirm: discardAsked, form: &formState{
		baseline: map[string]any{"edited": true},
		initial:  json.RawMessage(`{"edited":false}`),
	}}
	return m
}

// T1: ctrl+c and y during a save cancelled it halfway; one change landed and
// the user was told nothing.
func TestDiscardIsRefusedWhileTheSaveRuns(t *testing.T) {
	t.Parallel()
	for _, key := range []tea.KeyPressMsg{{Code: 'q', Text: "q"}, {Code: 'c', Mod: tea.ModCtrl}} {
		m, command := savingEditorModel(false).updateKey(key)
		if command != nil || m.editor() == nil || m.editor().discardConfirm {
			t.Fatalf("%s during a save: command %v, editor %#v", key, command, m.editor())
		}
		if m.feedback != savingFeedback {
			t.Fatalf("%s during a save was refused without a word: %q", key, m.feedback.text)
		}
	}
	m, _ := savingEditorModel(true).updateEditor(keyPress('y'))
	if m.editor() == nil || m.feedback != savingFeedback {
		t.Fatal("confirming the discard during a save closed the editor")
	}
}

// O5: a save that ends the connection dropped a running pause's result, and
// its spinner, now also the write slot, stayed for good.
func TestConnectionSaveFreesTheSlotOfAWriteItOrphans(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	oldGeneration := m.generation
	m.task = &editorState{requestID: 1, saving: true}
	m = sendAll(m, editorSavedMsg{generation: m.generation, requestID: 1, reconnect: true})
	m = sendAll(m, operationMsg{generation: oldGeneration, name: pausing, success: "Folder paused"})
	if m.operation != "" {
		t.Fatalf("spinner %q stays with no write running", m.operation)
	}
	if !strings.Contains(m.feedback.text, pausing+" is unknown") {
		t.Fatalf("the lost result was not mentioned: %q", m.feedback.text)
	}
}

// O4: a pause result closed a restart confirm the user had not answered.
func TestUnrelatedResultKeepsAnOpenConfirm(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	m.activeTab = notificationsTab
	m.noticeID = "restart"
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m = sendAll(m, enter, enter)
	if m.confirm() == nil || m.confirm().busy {
		t.Fatalf("restart confirm not open: %#v", m.task)
	}
	m = sendAll(m, operationMsg{generation: m.generation, name: pausing, success: "Folder paused"})
	if m.confirm() == nil {
		t.Fatal("the pause result closed the unanswered restart confirm")
	}
}

// The confirm's own result still closes it.
func TestConfirmClosesOnItsOwnResult(t *testing.T) {
	t.Parallel()
	m := restartFromNotice(t, slotModel())
	if m.confirm() == nil || !m.confirm().busy {
		t.Fatalf("restart confirm is not working: %#v", m.task)
	}
	m = sendAll(m, operationMsg{generation: m.generation, name: m.operation, success: "restart requested"})
	if m.confirm() != nil {
		t.Fatal("the restart result left its confirm open")
	}
}

// T4: a failed conflict restore was later reported as "Conflict copy restored".
func TestFailedConflictRestoreIsNotReportedAsDone(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.activeTab = conflictsTab
	m.conflicts.action = "Conflict copy restored"
	m.conflicts.requestID = 1
	m = sendAll(m, conflictsMsg{generation: m.generation, requestID: 1, err: errors.New("folder path changed")})
	m.conflicts.requestID = 2
	m = sendAll(m, conflictsMsg{generation: m.generation, requestID: 2})
	if strings.Contains(m.feedback.text, "restored") {
		t.Fatalf("failed restore reported as %q", m.feedback.text)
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

// T6: clicks edited a form while it was saving.
func TestClicksDoNotEditAFormWhileItSaves(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), &fakeClient{configDocument: json.RawMessage(`{
		"folders":[], "devices":[{"deviceID":"LOCAL","name":"Old"}],
		"options":{"minHomeDiskFree":{"value":1,"unit":"%"},"urAccepted":-1},
		"gui":{"address":"127.0.0.1:8384","apiKey":"secret"}
	}`)}, Options{})
	m.loading, m.link, m.width, m.height = false, linkOnline, 120, 36
	m.updatedAt = time.Now()
	m.snapshot.System.MyID = "LOCAL"
	m, command := m.openSettingsEditor("General")
	m, _ = m.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, m.editor().form, "devices.0.name", "Local")
	setFormField(t, m.editor().form, "options.minHomeDiskFree.value", "2")
	if m, command = m.saveEditor(); command == nil || !m.editor().saving {
		t.Fatalf("the settings are not saving: %v", m.editor().err)
	}
	document := func() string { raw, _ := m.editor().form.document(); return string(raw) }
	before := document()
	// The tab bar is screen row 4; the GUI tab holds checkboxes.
	m = sendAll(m, tea.MouseClickMsg(tea.Mouse{X: 12, Y: 4, Button: tea.MouseLeft}))
	for y := 6; y < 16; y++ {
		m = sendAll(m, tea.MouseClickMsg(tea.Mouse{X: 60, Y: y, Button: tea.MouseLeft}))
	}
	if document() != before {
		t.Fatal("a click changed the form while it was saving")
	}
}
