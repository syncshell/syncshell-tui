// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// confirmVerbs names each confirmed write in prompts and progress text.
var confirmVerbs = map[actionKind]string{
	actionRemoveFolder: "remove-folder",
	actionRemoveDevice: "remove-device",
	actionOverride:     "override",
	actionRevert:       "revert",
	actionRestart:      "restart",
	actionShutdown:     "shutdown",
}

func (m Model) openContextMenu() Model {
	switch m.activeTab {
	case notificationsTab:
		return m.openNoticeMenu()
	case conflictsTab:
		return m.openConflictMenu()
	}
	if m.focus == foldersFocus {
		return m.openFolderMenu()
	}
	return m.openDeviceMenu()
}

func (m Model) openFolderMenu() Model {
	folder, ok := m.selectedFolder()
	if !ok {
		return m
	}
	entries := []actionEntry{
		{label: "Edit folder", kind: actionEditFolder},
		{label: "Add folder", kind: actionAddFolder},
		{label: "Ignore patterns", kind: actionIgnores},
		{label: "Needed items", kind: actionNeededItems},
		{label: "Failed items", kind: actionFailedItems},
		{label: "Local changes", kind: actionLocalChanges},
	}
	if folder.Versioning.Type != "" {
		entries = append(entries, actionEntry{label: "Restore versions", kind: actionVersions})
	}
	status := m.snapshot.FolderStatus[folder.ID]
	state := folderStateCode(folder, status)
	if folder.Type == "sendonly" && state == "outofsync" {
		entries = append(entries, actionEntry{label: "Override remote changes", kind: actionOverride})
	}
	if (folder.Type == "receiveonly" || folder.Type == "receiveencrypted") &&
		status.ReceiveOnlyTotalItems > 0 &&
		(state == "outofsync" || state == "faileditems" || state == "localadditions") {
		entries = append(entries, actionEntry{label: "Revert local changes", kind: actionRevert})
	}
	entries = append(entries, actionEntry{label: "Remove folder", kind: actionRemoveFolder})
	m.task = &actionMenu{title: folderName(folder), entries: entries, subject: "folder:" + folder.ID}
	return m
}

func (m Model) openDeviceMenu() Model {
	device, ok := m.selectedDevice()
	if !ok {
		return m
	}
	local := device.DeviceID == m.snapshot.System.MyID
	entries := []actionEntry{{label: "Identification", kind: actionIdentification}}
	if local {
		entries = append(entries, actionEntry{label: "Settings", kind: actionSettings})
	} else {
		entries = append(entries, actionEntry{label: "Edit device", kind: actionEditDevice})
	}
	entries = append(entries, actionEntry{label: "Add device", kind: actionAddDevice})
	for _, folder := range m.snapshot.Config.Folders {
		entries = append(entries, actionEntry{
			label:  "Edit folder sharing: " + folderName(folder),
			kind:   actionEditFolderSharing,
			target: folder.ID,
		})
	}
	if !local {
		entries = append(entries,
			actionEntry{label: "Remote needed items", kind: actionRemoteNeeded},
			actionEntry{label: "Remove device", kind: actionRemoveDevice})
	}
	m.task = &actionMenu{
		title:   cmp.Or(device.Name, shortID(device.DeviceID)),
		entries: entries,
		subject: "device:" + device.DeviceID,
	}
	return m
}

func (m Model) openGlobalMenu() Model {
	entries := []actionEntry{
		{label: "Add folder", kind: actionAddFolder},
		{label: "Add remote device", kind: actionAddDevice},
		{label: "Settings", kind: actionSettings},
	}
	if m.themes != nil {
		entries = append(entries, actionEntry{
			label: "TUI theme: " + m.themes.ActiveLabel(), kind: actionTUITheme,
		})
	}
	entries = append(entries,
		actionEntry{label: "Advanced configuration", kind: actionAdvancedSettings},
		actionEntry{label: "LDAP settings", kind: actionSettingsLDAP},
		actionEntry{label: "Default folder", kind: actionDefaultFolder},
		actionEntry{label: "Default device", kind: actionDefaultDevice},
		actionEntry{label: "Default ignore patterns", kind: actionDefaultIgnores},
		actionEntry{label: "Ignored devices and folders", kind: actionIgnoredEntries},
		actionEntry{label: "Pause all folders", kind: actionPauseFolders},
		actionEntry{label: "Resume all folders", kind: actionResumeFolders},
		actionEntry{label: "Pause all remote devices", kind: actionPauseDevices},
		actionEntry{label: "Resume all remote devices", kind: actionResumeDevices},
		actionEntry{label: "Scan all folders", kind: actionScanAll},
		actionEntry{label: "Recent changes", kind: actionRecentChanges},
		actionEntry{label: "Connection diagnostics", kind: actionDiagnostics},
		actionEntry{label: "Logs", kind: actionLogs},
		actionEntry{label: "About", kind: actionAbout},
		actionEntry{label: "Restart Syncthing", kind: actionRestart},
		actionEntry{label: "Shut down Syncthing", kind: actionShutdown},
	)
	m.task = &actionMenu{title: "Global actions", entries: entries}
	return m
}

func (m Model) updateMenu(message tea.KeyPressMsg) (Model, tea.Cmd) {
	menu := m.menu()
	if menu == nil {
		return m, nil
	}
	switch message.String() {
	case "esc":
		m.task = nil
	case "up", "k":
		menu.index = wrapIndex(menu.index-1, len(menu.entries))
	case "down", "j":
		menu.index = wrapIndex(menu.index+1, len(menu.entries))
	case "enter":
		m.task = nil
		if !m.selectionIs(menu.subject) {
			m.feedback = footerNote{text: "The selection changed; nothing was done", role: roleWarning}
			return m, nil
		}
		return m.dispatchAction(menu.entries[menu.index])
	}
	return m, nil
}

// selectionIs reports whether the selected item is still subject; an empty
// subject belongs to a menu that acts on no selection.
func (m Model) selectionIs(subject string) bool {
	kind, id, _ := strings.Cut(subject, ":")
	switch kind {
	case "":
		return true
	case "folder":
		folder, ok := m.selectedFolder()
		return ok && folder.ID == id
	case "device":
		device, ok := m.selectedDevice()
		return ok && device.DeviceID == id
	case "notice":
		item, ok := m.selectedNotice()
		return ok && item.id == id
	case "conflict":
		group, ok := m.selectedConflict()
		return ok && group.ID == id
	}
	return false
}

func (m Model) dispatchAction(entry actionEntry) (Model, tea.Cmd) {
	switch entry.kind {
	case actionTUITheme:
		return m.openThemeMenu(), nil
	case actionSelectTheme:
		return m.selectTUITheme(entry.target)
	case actionSettings:
		return m.openSettingsEditor("General")
	case actionAdvancedSettings:
		return m.openEditor(editorState{title: "Advanced Configuration", advanced: true})
	case actionEditFolder:
		if folder, ok := m.selectedFolder(); ok {
			return m.openResourceEditor(syncthing.ResourceFolder, folder.ID)
		}
	case actionAddFolder:
		return m.openNewResourceEditor(syncthing.ResourceFolder, nil)
	case actionEditDevice:
		if device, ok := m.selectedDevice(); ok {
			return m.openResourceEditor(syncthing.ResourceDevice, device.DeviceID)
		}
	case actionAddDevice:
		return m.openNewResourceEditor(syncthing.ResourceDevice, nil)
	case actionEditFolderSharing:
		updated, command := m.openResourceEditor(syncthing.ResourceFolder, entry.target)
		updated.editor().initialTab = "Sharing"
		return updated, command
	case actionSettingsLDAP:
		return m.openSectionEditor(syncthing.SectionLDAP)
	case actionDefaultFolder:
		return m.openSectionEditor(syncthing.SectionDefaultFolder)
	case actionDefaultDevice:
		return m.openSectionEditor(syncthing.SectionDefaultDevice)
	case actionDefaultIgnores:
		return m.openSectionEditor(syncthing.SectionDefaultIgnores)
	case actionIgnores:
		if folder, ok := m.selectedFolder(); ok {
			return m.openEditor(editorState{title: "Edit ignore patterns", ignoreFolderID: folder.ID})
		}

	case actionNeededItems:
		return m.openFolderItems(syncthing.ItemsNeeded)
	case actionFailedItems:
		return m.openFolderItems(syncthing.ItemsFailed)
	case actionLocalChanges:
		return m.openFolderItems(syncthing.ItemsLocalChanges)
	case actionRemoteNeeded:
		return m.openRemoteItems()
	case actionVersions:
		return m.openVersions()
	case actionRecentChanges:
		return m.openViewer(viewerRecentChanges, "")
	case actionDiagnostics:
		return m.openViewer(viewerDiagnostics, "")
	case actionLogs:
		return m.openViewer(viewerLogs, "")
	case actionAbout:
		return m.openViewer(viewerAbout, "")
	case actionIdentification:
		if device, ok := m.selectedDevice(); ok {
			return m.openViewer(viewerIdentification, device.DeviceID)
		}
	case actionIgnoredEntries:
		return m.openIgnored()
	case actionOpenConflictFolder:
		return m.openConflictFolder()

	case actionPauseFolders, actionResumeFolders:
		return m.pauseAllFolders(entry.kind == actionPauseFolders)
	case actionPauseDevices, actionResumeDevices:
		return m.pauseAllDevices(entry.kind == actionPauseDevices)
	case actionScanAll:
		if m.operation != "" {
			return m, nil
		}
		m.operation = "folder scan"
		return m, scanCmd(m.ctx, m.client, m.generation, "")

	case actionRemoveFolder, actionRemoveDevice, actionOverride, actionRevert,
		actionRestart, actionShutdown:
		return m.askConfirmation(entry.kind), nil
	case actionRestoreConflict:
		return m.confirmConflictRestore(entry.target)

	case actionNoticeSettings, actionNoticeRestart, actionNoticeAddDevice,
		actionNoticeAddFolder, actionNoticeShare, actionNoticeIgnore,
		actionNoticeDismiss, actionNoticeAcknowledge,
		actionNoticeYes, actionNoticeNo, actionNoticeEnableCrashReporting,
		actionNoticeDisableCrashReporting:
		return m.dispatchNoticeAction(entry.kind)

	default:
		m.err = fmt.Errorf("unknown action %d", entry.kind)
	}
	return m, nil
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

// askConfirmation opens the prompt for a write acting on the current selection,
// or leaves m unchanged when that selection no longer exists.
func (m Model) askConfirmation(kind actionKind) Model {
	folder, folderOK := m.selectedFolder()
	device, deviceOK := m.selectedDevice()
	switch kind {
	case actionRemoveFolder:
		if folderOK {
			m.task = &confirmState{
				title:  "Remove folder " + folderName(folder) + "?",
				detail: "The Syncthing folder record will be removed. Files remain on disk.",
				kind:   kind,
				target: folder.ID,
			}
		}
	case actionRemoveDevice:
		if deviceOK {
			m.task = &confirmState{
				title: "Remove device " + cmp.Or(device.Name, shortID(device.DeviceID)) + "?",
				detail: "Device " + device.DeviceID +
					" and all of its folder-sharing memberships will be removed.",
				kind:   kind,
				target: device.DeviceID,
			}
		}
	case actionOverride:
		if folderOK {
			m.task = &confirmState{
				title:  "Override remote changes for " + folder.ID + "?",
				detail: "Other devices will be overwritten to match this device; remote-only files may be deleted.",
				kind:   kind,
				target: folder.ID,
			}
		}
	case actionRevert:
		if folderOK {
			m.task = &confirmState{
				title:  "Revert local changes for " + folder.ID + "?",
				detail: "Local content will be overwritten to match peers; local-only files may be deleted.",
				kind:   kind,
				target: folder.ID,
			}
		}
	case actionRestart, actionShutdown:
		verb := confirmVerbs[kind]
		m.task = &confirmState{
			title:  strings.ToUpper(verb[:1]) + verb[1:] + " Syncthing?",
			detail: "The selected daemon will " + verb + ".",
			kind:   kind,
		}
	}
	return m
}

// slotTaken refuses a new tracked write while another runs: only one may run,
// and the running one's result must still be the one that frees the slot.
func (m Model) slotTaken() (Model, bool) {
	if m.operation == "" {
		return m, false
	}
	m.feedback = footerNote{text: "Another change is still running: " + m.operation, role: roleWarning}
	return m, true
}

func (m Model) startOperation(
	name string,
	action func(context.Context) error,
) (Model, tea.Cmd) {
	if refused, busy := m.slotTaken(); busy {
		return refused, nil
	}
	m.operation = name
	return m, func() tea.Msg {
		return operationMsg{
			generation: m.generation,
			name:       name,
			success:    name + " complete",
			err:        action(m.ctx),
		}
	}
}

type bulkMsg struct {
	generation int64
	name       string
	done       string
	failures   syncthing.BulkFailures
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
		verb, done = "pausing", "paused"
	}
	return m.startBulk(verb+" all "+noun, "All "+noun+" "+done, func(ctx context.Context) syncthing.BulkFailures {
		return m.client.SetResourcesPaused(ctx, kind, ids, paused)
	})
}

// startBulk runs action under the operation name; done is the footer text
// once every item succeeded.
func (m Model) startBulk(
	name string,
	done string,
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
		m.feedback = footerNote{text: msg.done, role: roleSuccess}
	} else {
		parts := make([]string, 0, len(msg.failures))
		for _, id := range sortedKeys(msg.failures) {
			parts = append(parts, id+": "+msg.failures[id])
		}
		m.feedback = footerNote{text: "Partial failure: " + strings.Join(parts, "; "), role: roleDanger}
	}
	return m.startHydration()
}

func (m Model) updateConfirm(message tea.KeyPressMsg) (Model, tea.Cmd) {
	confirm := m.confirm()
	if confirm == nil || confirm.busy {
		return m, nil
	}
	switch message.String() {
	case "n", "N", "esc":
		m.task = nil
	case "y", "Y":
		if confirm.kind == actionRestoreConflict {
			m.task = nil
			return m.restoreConflictAction(confirm.target, confirm.path)
		}
		if refused, busy := m.slotTaken(); busy {
			refused.task = nil
			return refused, nil
		}
		confirm.busy = true
		m.operation = "confirm " + confirmVerbs[confirm.kind]
		return m, m.confirmedActionCmd(*confirm)
	}
	return m, nil
}

func (m Model) confirmedActionCmd(confirm confirmState) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, longOperation)
		defer cancel()
		var err error
		lifecycle := ""
		switch confirm.kind {
		case actionRemoveFolder:
			err = m.client.DeleteResource(ctx, syncthing.ResourceFolder, confirm.target)
		case actionRemoveDevice:
			err = m.client.DeleteResource(ctx, syncthing.ResourceDevice, confirm.target)
		case actionOverride:
			err = m.client.Override(ctx, confirm.target)
		case actionRevert:
			err = m.client.Revert(ctx, confirm.target)
		case actionRestart:
			lifecycle = "restart"
			err = m.client.Restart(ctx)
		case actionShutdown:
			lifecycle = "shutdown"
			err = m.client.Shutdown(ctx)
		}
		verb := confirmVerbs[confirm.kind]
		return operationMsg{
			generation: m.generation,
			name:       "confirm " + verb,
			success:    strings.ReplaceAll(verb, "-", " ") + " requested",
			lifecycle:  lifecycle,
			err:        err,
		}
	}
}

func wrapIndex(index, length int) int {
	if length == 0 {
		return 0
	}
	index %= length
	if index < 0 {
		index += length
	}
	return index
}
