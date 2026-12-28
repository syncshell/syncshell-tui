// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func (m Model) openContextMenu() Model {
	switch m.activeTab {
	case notificationsTab:
		return m.openNoticeMenu()
	case conflictsTab:
		return m.openConflictMenu()
	}
	switch m.focus {
	case foldersFocus:
		return m.openFolderMenu()
	case filesFocus:
		return m.openFileMenu()
	}
	return m.openDeviceMenu()
}

func (m Model) openFolderMenu() Model {
	folder, ok := m.selectedFolder()
	if !ok {
		return m
	}
	entries := []actionEntry{
		{label: "Open in [Files] view", kind: actionOpenTree},
		{label: "Open in file manager", kind: actionOpenFolder},
		{label: "Show QR code", kind: actionShowCode},
		{label: "Edit folder", kind: actionEditFolder},
		{label: "Add folder", kind: actionAddFolder},
		{label: "Ignore patterns", kind: actionIgnores},
		{label: "Out of sync items", kind: actionNeededItems},
		{label: "Failed items", kind: actionFailedItems},
		{label: "Locally changed items", kind: actionLocalChanges},
	}
	if folder.Versioning.Type != "" {
		entries = append(entries, actionEntry{label: "Restore versions", kind: actionVersions})
	}
	status := m.snapshot.FolderStatus[folder.ID]
	state := folderStateCode(folder, status)
	if folder.Type == "sendonly" && state == "outofsync" {
		entries = append(entries, actionEntry{label: "Override changes", kind: actionOverride})
	}
	if (folder.Type == "receiveonly" || folder.Type == "receiveencrypted") &&
		status.ReceiveOnlyTotalItems > 0 &&
		slices.Contains([]string{"outofsync", "faileditems", "device-waiting", "localadditions", "localunencrypted"}, state) {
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
			actionEntry{label: "Out of sync items", kind: actionRemoteNeeded},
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
		actionEntry{label: "Icons: " + iconLabels[m.icons.profile], kind: actionIcons},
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
		actionEntry{label: "Rescan all folders", kind: actionScanAll},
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
	case "file":
		row, ok := m.chosenFile()
		return ok && row.key.folder+"\x00"+row.key.path == id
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
	case actionOpenTree:
		return m.openTree()
	case actionOpenFile, actionOpenFileFolder:
		return m.openFile(entry.kind == actionOpenFileFolder)
	case actionShowFile:
		return m.showInTree(m.files.chosen, false), nil
	case actionFolderDetails:
		return m.showFolder(), nil
	case actionShowCode:
		return m.showCode(), nil
	case actionOpenFolder:
		return m.openFolder()
	case actionRescanFiles:
		return m.rescanFiles()
	case actionIcons:
		return m.nextIcons(), nil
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
	case actionOpenConflictFile:
		return m.openConflict(entry.target)
	case actionOpenConflictFolder:
		group, _ := m.selectedConflict()
		return m.openConflict(conflictdomain.Parent(group.Path))
	case actionCompareConflict:
		return m.openCompare(entry.target)

	case actionPauseFolders, actionResumeFolders:
		return m.pauseAllFolders(entry.kind == actionPauseFolders)
	case actionPauseDevices, actionResumeDevices:
		return m.pauseAllDevices(entry.kind == actionPauseDevices)
	case actionScanAll:
		return m.startScan("Rescan of all folders requested", "")

	case actionRemoveFolder, actionRemoveDevice, actionOverride, actionRevert,
		actionRestart, actionShutdown:
		return m.askConfirmation(entry.kind), nil
	case actionRestoreConflict:
		return m.confirmConflictRestore(entry.target)
	case actionChooseCopy:
		return m.chooseCopy(entry), nil
	case actionKeepVersion:
		return m.confirmKeepVersion(entry.target)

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

func (m Model) menuView() string {
	lines := []string{m.styles.selected.Render(sanitize(m.menu().title)), ""}
	visible := max(3, m.rows()-14)
	start := max(0, m.menu().index-visible/2)
	end := min(len(m.menu().entries), start+visible)
	start = max(0, end-visible)
	if start > 0 {
		lines = append(lines, m.styles.muted.Render("  ..."))
	}
	for index, entry := range m.menu().entries[start:end] {
		index += start
		marker := "  "
		line := entry.label
		if index == m.menu().index {
			marker = "> "
			line = m.styles.selected.Render(line)
		}
		lines = append(lines, marker+line)
	}
	if end < len(m.menu().entries) {
		lines = append(lines, m.styles.muted.Render("  ..."))
	}
	lines = append(lines, "", m.styles.muted.Render("Enter choose  Esc close"))
	return strings.Join(lines, "\n")
}
