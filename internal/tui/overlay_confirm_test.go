// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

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
			t.Errorf("action %d was sent without a question", kind)
		}
		if confirm := asked.confirm(); confirm == nil || confirm.kind != kind || confirm.busy {
			t.Errorf("action %d does not ask: %+v", kind, confirm)
		}
		if refused := sendAll(asked, keyPress('n')); refused.task != nil || refused.operation != "" {
			t.Errorf("action %d goes on after n", kind)
		}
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
	m = sendAll(m, operationMsg{generation: m.generation, name: m.operation, success: "restart requested", kind: actionRestart})
	if m.confirm() != nil {
		t.Fatal("the restart result left its confirm open")
	}
}

// O1: a second restart while the first is awaited left a busy confirm that
// no result could close.
func TestSecondRestartIsRefusedWhileTheFirstIsAwaited(t *testing.T) {
	t.Parallel()
	m := restartFromNotice(t, slotModel())
	m = sendAll(m, operationMsg{generation: m.generation, name: "confirm restart",
		success: "restart requested", kind: actionRestart})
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
