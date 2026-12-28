// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// restartFromNotice opens the "Restart needed" notice, picks Restart and
// presses y.
func restartFromNotice(t *testing.T, m Model) Model {
	t.Helper()
	m.activeTab, m.region = notificationsTab, focusMaster
	m.noticeID = "restart"
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m = sendAll(m, enter)
	if m.region != focusDetail || m.task != nil {
		t.Fatalf("enter did not go to the details: region %d, task %#v", m.region, m.task)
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
	subjects := map[actionKind]string{
		actionRemoveFolder: "Remove folder docs", actionRemoveDevice: "Remove device laptop",
		actionOverride: "Override changes for docs", actionRevert: "Revert local changes for docs",
		actionRestart: "Restart Syncthing", actionShutdown: "Shutdown Syncthing",
	}
	for kind := range subjects {
		model := slotModel()
		model.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "REMOTE", Name: "laptop"}}
		model.deviceID = "REMOTE"
		asked, command := model.dispatchAction(actionEntry{kind: kind})
		if command != nil {
			t.Errorf("action %d was sent without a question", kind)
		}
		confirm := asked.confirm()
		if confirm == nil || confirm.busy {
			t.Fatalf("action %d does not ask", kind)
		}
		if want := subjects[kind]; !strings.Contains(confirm.title, want) || confirm.detail == "" {
			t.Errorf("action %d asks %q, %q; want %q and what happens", kind, confirm.title, confirm.detail, want)
		}
		if refused := sendAll(asked, keyPress('n')); refused.task != nil || refused.operation != "" {
			t.Errorf("action %d goes on after n", kind)
		}
	}
}

// A pause result closed a restart confirm the user had not answered.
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

// A second restart while the first is awaited left a busy confirm that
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

func TestConfirmedActionWritesWhatItAsked(t *testing.T) {
	t.Parallel()
	for kind, want := range map[actionKind]string{
		actionRemoveFolder: "delete folder/docs", actionRemoveDevice: "delete device/REMOTE",
		actionOverride: "override docs", actionRevert: "revert docs",
		actionRestart: "restart", actionShutdown: "shutdown",
	} {
		client := &fakeClient{}
		m := slotModel()
		m.client, m.deviceID = client, "REMOTE"
		m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "REMOTE"}, {DeviceID: "OTHER"}}
		m, command := m.askConfirmation(kind).updateKey(keyPress('y'))
		if command == nil {
			t.Fatalf("%q: y sent nothing", want)
		}
		result := command()
		if !slices.Equal(client.writes, []string{want}) {
			t.Errorf("written: %q, want %q", client.writes, want)
		}
		if m = sendAll(m, result); m.task != nil || (kind == actionShutdown) != (m.link == linkShutdown) ||
			(kind == actionRestart) != (m.restart != nil) {
			t.Errorf("after %q: task %T, link %d, restart %v", want, m.task, m.link, m.restart)
		}
	}
}

// Changed access data end the link, and nothing is read after that. A restart
// then waited for a new start that nobody could see, and refused every other
// change with it.
func TestRestartWithoutALinkDoesNotWait(t *testing.T) {
	t.Parallel()
	saved := func(m Model) Model { // the settings are saved, with a new password
		m.task = &editorState{requestID: 1, saving: true}
		return sendAll(m, editorSavedMsg{generation: m.generation, requestID: 1, reconnect: true})
	}
	restart := func(m Model) Model {
		m, command := m.askConfirmation(actionRestart).updateKey(keyPress('y'))
		if command == nil {
			t.Fatal("the restart was not sent")
		}
		return sendAll(m, command())
	}
	for name, m := range map[string]Model{
		"restart after the change":  restart(saved(slotModel())),
		"restart before the change": saved(restart(slotModel())),
	} {
		if m.restart != nil || m.operation != "" || m.programStatus().msg == "Restarting Syncthing" {
			t.Errorf("%s: waits for %q, tab %+v", name, m.operation, m.programStatus())
		}
		if m.err != nil || m.feedback.text == "" {
			t.Errorf("%s: says %q, error %v", name, m.feedback.text, m.err)
		}
	}
}
