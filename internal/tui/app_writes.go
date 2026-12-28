// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// longOperation bounds daemon work that outlasts one ordinary request, such as
// scans, saves with restarts, and restores. Shorter requests rely on the
// client's default deadline.
const longOperation = 2 * time.Minute

type operationMsg struct {
	generation int64
	name       string
	success    string
	role       statusRole // of the success, green by default
	kind       actionKind // of a confirmed write
	err        error
}

// readOnlyFeedback is for the choice in tui.toml or -read-only. The client refuses
// as well, so nothing depends on every place asking first.
var readOnlyFeedback = footerNote{text: "Read only: nothing is changed", role: roleWarning}

// slotTaken refuses a new tracked write while another runs: only one may run,
// and the running one's result must still be the one that frees the slot.
func (m Model) slotTaken() (Model, bool) {
	if m.readOnly {
		m.feedback = readOnlyFeedback
		return m, true
	}
	if m.operation == "" {
		return m, false
	}
	m.feedback = footerNote{text: "Another change is still running: " + m.operation, role: roleWarning}
	return m, true
}

// startWrite runs write as the one tracked write; result is what it reports,
// "<name> complete" by default.
func (m Model) startWrite(result operationMsg, write func(context.Context) error) (Model, tea.Cmd) {
	if refused, busy := m.slotTaken(); busy {
		return refused, nil
	}
	m.operation = result.name
	return m, func() tea.Msg {
		result.generation = m.generation
		result.success = cmp.Or(result.success, result.name+" complete")
		result.err = write(m.ctx)
		return result
	}
}

func (m Model) updateOperation(msg operationMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.name != m.operation {
		return m, nil
	}
	m.operation = ""
	// Only the confirm whose write this is closes; one the user has not
	// answered yet stays open.
	if confirm := m.confirm(); confirm != nil && confirm.busy && msg.kind == confirm.kind {
		m.task = nil
	}
	if msg.err != nil {
		m.err = msg.err
		m.feedback = footerNote{text: msg.name + " failed", role: roleDanger}
		return m, nil
	}
	switch msg.kind {
	case actionShutdown:
		m.link = linkShutdown
		m.feedback = footerNote{text: "Syncthing shutdown completed", role: roleSuccess}
		m.generation++
		return m, nil
	case actionRestart:
		if m.link.ended() {
			break // nothing is read any more, so no new start would be seen
		}
		m.restart = &restartWait{
			start:    m.snapshot.System.StartTime,
			deadline: time.Now().Add(restartWaitLimit),
		}
		m.operation = "waiting for Syncthing restart"
		return m.startHydration()
	}
	m.feedback = footerNote{text: msg.success, role: cmp.Or(msg.role, roleSuccess)}
	if msg.kind == actionIgnoredEntries && m.ignored() != nil {
		updated, list := m.reloadIgnored()
		updated, state := updated.startHydration()
		return updated, tea.Batch(list, state)
	}
	return m.startHydration()
}

type bulkMsg struct {
	generation int64
	name       string
	done       footerNote
	failures   syncthing.BulkFailures
}

// startBulk runs action under the operation name; done is the footer note once
// every item succeeded.
func (m Model) startBulk(
	name string,
	done footerNote,
	action func(context.Context) syncthing.BulkFailures,
) (Model, tea.Cmd) {
	if refused, busy := m.slotTaken(); busy {
		return refused, nil
	}
	m.operation = name
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, longOperation)
		defer cancel()
		return bulkMsg{m.generation, name, done, action(ctx)}
	}
}

func (m Model) updateBulk(msg bulkMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.name != m.operation {
		return m, nil
	}
	m.operation = ""
	if len(msg.failures) == 0 {
		m.feedback = msg.done
	} else {
		parts := make([]string, 0, len(msg.failures))
		for _, id := range sortedKeys(msg.failures) {
			parts = append(parts, id+": "+msg.failures[id])
		}
		m.feedback = footerNote{text: "Partial failure: " + strings.Join(parts, "; "), role: roleDanger}
	}
	return m.startHydration()
}

func (m Model) pauseSelected() (Model, tea.Cmd) {
	if m.activeTab != overviewTab || m.link != linkOnline {
		return m, nil
	}
	if m.focus == filesFocus && m.files.chosen.path != "" {
		m.feedback = footerNote{text: "Only a whole folder can be paused; choose it in the tree", role: roleWarning}
		return m, nil
	}
	if m.focus != devicesFocus {
		folder, ok := m.selectedFolder()
		if !ok {
			return m, nil
		}
		return m.startWrite(operationMsg{name: "folder pause", success: pauseNote(folderName(folder), !folder.Paused), role: pauseRole(!folder.Paused)},
			func(ctx context.Context) error {
				return m.client.SetFolderPaused(ctx, folder.ID, !folder.Paused)
			})
	}
	device, ok := m.selectedDevice()
	if !ok {
		return m, nil
	}
	if device.DeviceID == m.snapshot.System.MyID {
		// Syncthing cannot pause itself. As in Syncshell Web, this stands for
		// all folders.
		if len(m.snapshot.Config.Folders) == 0 {
			m.feedback = footerNote{text: "There are no folders to pause", role: roleWarning}
			return m, nil
		}
		folders, _ := m.paused()
		return m.pauseAllFolders(folders < len(m.snapshot.Config.Folders))
	}
	return m.startWrite(operationMsg{name: "device pause", success: pauseNote(deviceName(device, false), !device.Paused), role: pauseRole(!device.Paused)},
		func(ctx context.Context) error {
			return m.client.SetDevicePaused(ctx, device.DeviceID, !device.Paused)
		})
}

// pauseNote also says how to undo a pause, as p is easily hit by accident.
func pauseNote(name string, paused bool) string {
	if paused {
		return name + " paused; press p again to resume"
	}
	return name + " resumed"
}

// pauseRole colors a pause like the paused state itself, not like good news.
func pauseRole(paused bool) statusRole {
	if paused {
		return roleWarning
	}
	return roleSuccess
}

// paused counts the paused folders and remote devices.
func (m Model) paused() (folders, devices int) {
	for _, folder := range m.snapshot.Config.Folders {
		if folder.Paused {
			folders++
		}
	}
	for _, device := range m.snapshot.Config.Devices {
		if device.Paused && device.DeviceID != m.snapshot.System.MyID {
			devices++
		}
	}
	return folders, devices
}

func (m Model) pauseAllFolders(paused bool) (Model, tea.Cmd) {
	ids := make([]string, 0, len(m.snapshot.Config.Folders))
	for _, folder := range m.snapshot.Config.Folders {
		ids = append(ids, folder.ID)
	}
	return m.startBulkPause(syncthing.ResourceFolder, ids, paused)
}

func (m Model) pauseAllDevices(paused bool) (Model, tea.Cmd) {
	var ids []string
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID != m.snapshot.System.MyID {
			ids = append(ids, device.DeviceID)
		}
	}
	return m.startBulkPause(syncthing.ResourceDevice, ids, paused)
}

func (m Model) startBulkPause(
	kind syncthing.ResourceKind,
	ids []string,
	paused bool,
) (Model, tea.Cmd) {
	noun, verb, done := "folders", "resuming", "resumed"
	if kind == syncthing.ResourceDevice {
		noun = "remote devices"
	}
	if paused {
		verb, done = "pausing", "paused; ctrl+p can resume them"
	}
	return m.startWrite(operationMsg{name: verb + " all " + noun, success: "All " + noun + " " + done, role: pauseRole(paused)},
		func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, longOperation)
			defer cancel()
			return m.client.SetResourcesPaused(ctx, kind, ids, paused)
		})
}

func (m Model) scanSelected() (Model, tea.Cmd) {
	if m.activeTab == overviewTab && m.focus == filesFocus {
		return m.rescanFiles()
	}
	if m.activeTab != overviewTab || m.focus != foldersFocus || m.link != linkOnline {
		return m, nil
	}
	folder, ok := m.selectedFolder()
	if !ok {
		return m, nil
	}
	if folder.Paused && m.operation == "" {
		m.feedback = footerNote{text: sanitize(folderName(folder)) + " is paused; resume it with p to rescan", role: roleWarning}
		return m, nil
	}
	return m.startScan("Folder rescan requested", folder.ID)
}

// startScan scans one folder, or all with an empty folderID.
func (m Model) startScan(success, folderID string) (Model, tea.Cmd) {
	return m.startWrite(operationMsg{name: "folder rescan", success: success}, func(ctx context.Context) error {
		return requestScan(ctx, m.client, folderID, "")
	})
}

// scanAnswerWait is how long a scan request may take to fail. Syncthing answers
// db/scan only once the scan ends, so a request still open after this has been
// accepted; folder state events report the rest.
const scanAnswerWait = 3 * time.Second

// requestScan returns early errors, such as an unknown folder, and otherwise
// leaves the request running so the scan never holds the operation slot.
// An empty folderID scans all folders, an empty subdirectory all of a folder.
func requestScan(ctx context.Context, client Client, folderID, subdirectory string) error {
	done := make(chan error, 1)
	go func() {
		requestCtx, cancel := context.WithTimeout(ctx, longOperation)
		defer cancel()
		done <- client.Scan(requestCtx, folderID, subdirectory)
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(scanAnswerWait):
		return nil
	}
}
