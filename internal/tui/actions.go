// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

func (m Model) openContextMenu() Model {
	if m.activeTab == notificationsTab {
		return m.openNoticeMenu()
	}
	if m.activeTab == conflictsTab {
		return m.openConflictMenu()
	}
	if m.activeTab != overviewTab {
		return m
	}
	if m.focus == foldersFocus {
		folder, ok := m.selectedFolder()
		if !ok {
			return m
		}
		name := folder.Label
		if name == "" {
			name = folder.ID
		}
		entries := []actionEntry{
			{"Edit folder", "edit-folder"},
			{"Add folder", "add-folder"},
			{"Ignore patterns", "ignores"},
			{"Needed items", "needed"},
			{"Failed items", "failed"},
			{"Local changes", "local-changes"},
		}
		if folder.Versioning.Type != "" {
			entries = append(entries, actionEntry{"Restore versions", "versions"})
		}
		status := m.snapshot.FolderStatus[folder.ID]
		state := folderStateCode(folder, status)
		if folder.Type == "sendonly" && state == "outofsync" {
			entries = append(entries, actionEntry{"Override remote changes", "override"})
		}
		if (folder.Type == "receiveonly" || folder.Type == "receiveencrypted") &&
			status.ReceiveOnlyTotalItems > 0 &&
			(state == "outofsync" || state == "faileditems" || state == "localadditions") {
			entries = append(entries, actionEntry{"Revert local changes", "revert"})
		}
		entries = append(entries, actionEntry{"Remove folder", "remove-folder"})
		m.setTaskSurface(surfaceMenu)
		m.menu = &actionMenu{title: name, entries: entries}
		return m
	}
	device, ok := m.selectedDevice()
	if !ok {
		return m
	}
	name := device.Name
	if name == "" {
		name = shortID(device.DeviceID)
	}
	entries := []actionEntry{
		{"Identification", "identification"},
	}
	if device.DeviceID == m.snapshot.System.MyID {
		entries = append(entries, actionEntry{"Settings", "settings"})
	} else {
		entries = append(entries, actionEntry{"Edit device", "edit-device"})
	}
	entries = append(entries, actionEntry{"Add device", "add-device"})
	for _, folder := range m.snapshot.Config.Folders {
		name := folder.Label
		if name == "" {
			name = folder.ID
		}
		entries = append(entries, actionEntry{
			"Edit folder sharing: " + name,
			"edit-folder-sharing:" + folder.ID,
		})
	}
	if device.DeviceID != m.snapshot.System.MyID {
		entries = append(entries,
			actionEntry{"Remote needed items", "remote-needed"},
			actionEntry{"Remove device", "remove-device"})
	}
	m.setTaskSurface(surfaceMenu)
	m.menu = &actionMenu{title: name, entries: entries}
	return m
}

func (m Model) openGlobalMenu() Model {
	entries := []actionEntry{
		{"Add folder", "add-folder"},
		{"Add remote device", "add-device"},
		{"Settings", "settings"},
	}
	if m.themes != nil {
		entries = append(entries, actionEntry{
			"TUI theme: " + m.themes.ActiveLabel(), "tui-theme",
		})
	}
	entries = append(entries, []actionEntry{
		{"Advanced configuration", "advanced-settings"},
		{"LDAP settings", "settings-ldap"},
		{"Default folder", "default-folder"},
		{"Default device", "default-device"},
		{"Default ignore patterns", "default-ignores"},
		{"Ignored devices and folders", "ignored-entries"},
		{"Pause all folders", "pause-folders"},
		{"Resume all folders", "resume-folders"},
		{"Pause all remote devices", "pause-devices"},
		{"Resume all remote devices", "resume-devices"},
		{"Scan all folders", "scan-all"},
		{"Recent changes", "recent-changes"},
		{"Connection diagnostics", "diagnostics"},
		{"Logs", "logs"},
		{"Logging levels", "log-levels"},
		{"Usage report", "usage-report"},
		{"Save support bundle", "support-bundle"},
		{"About", "about"},
		{"Restart Syncthing", "restart"},
		{"Shut down Syncthing", "shutdown"},
	}...)
	if m.snapshot.Upgrade != nil && m.snapshot.Upgrade.Newer {
		entries = append(entries, actionEntry{"Upgrade Syncthing", "upgrade"})
	}
	m.setTaskSurface(surfaceMenu)
	m.menu = &actionMenu{title: "Global actions", entries: entries}
	return m
}

func (m Model) updateMenu(message tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.menu == nil {
		return m, nil
	}
	switch message.String() {
	case "esc":
		m.closeTaskSurface(surfaceMenu)
	case "up", "k":
		m.menu.index = wrapIndex(m.menu.index-1, len(m.menu.entries))
	case "down", "j":
		m.menu.index = wrapIndex(m.menu.index+1, len(m.menu.entries))
	case "enter":
		entry := m.menu.entries[m.menu.index]
		m.closeTaskSurface(surfaceMenu)
		return m.dispatchAction(entry.action)
	}
	return m, nil
}

func (m Model) dispatchAction(action string) (Model, tea.Cmd) {
	if strings.HasPrefix(action, "theme-select:") {
		return m.selectTUITheme(strings.TrimPrefix(action, "theme-select:"))
	}
	if strings.HasPrefix(action, "restore-conflict-") {
		return m.confirmConflictRestore(action)
	}
	if strings.HasPrefix(action, "edit-folder-sharing:") {
		folderID := strings.TrimPrefix(action, "edit-folder-sharing:")
		return m.openResourceEditor(syncthing.ResourceFolder, folderID, false)
	}
	if updated, command, ok := m.dispatchEditorAction(action); ok {
		return updated, command
	}
	if updated, command, ok := m.dispatchContentAction(action); ok {
		return updated, command
	}
	if updated, command, ok := m.dispatchConfirmationAction(action); ok {
		return updated, command
	}
	if updated, command, ok := m.dispatchNoticeAction(action); ok {
		return updated, command
	}
	m.err = fmt.Errorf("unknown action %q", action)
	return m, nil
}

func (m Model) dispatchEditorAction(action string) (Model, tea.Cmd, bool) {
	switch action {
	case "tui-theme":
		return m.openThemeMenu(), nil, true
	case "settings":
		updated, command := m.openSettingsEditor("General")
		return updated, command, true
	case "advanced-settings":
		updated, command := m.openAdvancedEditor()
		return updated, command, true
	case "edit-folder":
		folder, ok := m.selectedFolder()
		if ok {
			updated, command := m.openResourceEditor(syncthing.ResourceFolder, folder.ID, false)
			return updated, command, true
		}
	case "add-folder":
		updated, command := m.openResourceEditor(syncthing.ResourceFolder, "", true)
		return updated, command, true
	case "edit-device":
		device, ok := m.selectedDevice()
		if ok {
			updated, command := m.openResourceEditor(syncthing.ResourceDevice, device.DeviceID, false)
			return updated, command, true
		}
	case "add-device":
		updated, command := m.openResourceEditor(syncthing.ResourceDevice, "", true)
		return updated, command, true
	case "settings-ldap":
		updated, command := m.openSectionEditor(syncthing.SectionLDAP)
		return updated, command, true
	case "default-folder":
		updated, command := m.openSectionEditor(syncthing.SectionDefaultFolder)
		return updated, command, true
	case "default-device":
		updated, command := m.openSectionEditor(syncthing.SectionDefaultDevice)
		return updated, command, true
	case "default-ignores":
		updated, command := m.openSectionEditor(syncthing.SectionDefaultIgnores)
		return updated, command, true
	case "log-levels":
		updated, command := m.openLogLevelEditor()
		return updated, command, true
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m Model) dispatchContentAction(action string) (Model, tea.Cmd, bool) {
	switch action {
	case "needed":
		updated, command := m.openFolderItems(syncthing.ItemsNeeded)
		return updated, command, true
	case "failed":
		updated, command := m.openFolderItems(syncthing.ItemsFailed)
		return updated, command, true
	case "local-changes":
		updated, command := m.openFolderItems(syncthing.ItemsLocalChanges)
		return updated, command, true
	case "remote-needed":
		updated, command := m.openRemoteItems()
		return updated, command, true
	case "ignores":
		if folder, ok := m.selectedFolder(); ok {
			updated, command := m.openIgnoreEditor(folder.ID)
			return updated, command, true
		}
	case "versions":
		updated, command := m.openVersions()
		return updated, command, true
	case "recent-changes", "diagnostics", "logs", "usage-report":
		updated, command := m.openViewer(action)
		return updated, command, true
	case "about":
		updated, command := m.openViewer("about")
		return updated, command, true
	case "identification":
		device, ok := m.selectedDevice()
		if !ok {
			return m, nil, true
		}
		updated, _ := m.openViewer("identification")
		updated.viewer.target = device.DeviceID
		return updated, updated.loadViewerCmd(), true
	case "support-bundle":
		updated, command := m.openSupportPrompt()
		return updated, command, true
	case "ignored-entries":
		updated, command := m.openIgnored()
		return updated, command, true
	case "pause-folders", "resume-folders":
		paused := action == "pause-folders"
		ids := make([]string, 0, len(m.snapshot.Config.Folders))
		for _, folder := range m.snapshot.Config.Folders {
			ids = append(ids, folder.ID)
		}
		updated, command := m.startBulkPause(syncthing.ResourceFolder, ids, paused)
		return updated, command, true
	case "pause-devices", "resume-devices":
		paused := action == "pause-devices"
		var ids []string
		for _, device := range m.snapshot.Config.Devices {
			if device.DeviceID != m.snapshot.System.MyID {
				ids = append(ids, device.DeviceID)
			}
		}
		updated, command := m.startBulkPause(syncthing.ResourceDevice, ids, paused)
		return updated, command, true
	case "scan-all":
		updated, command := m.startOperation("scan all folders", func(ctx context.Context) error {
			return m.client.Scan(ctx, "", "")
		})
		return updated, command, true
	case "open-conflict-folder":
		updated, command := m.openConflictFolder()
		return updated, command, true
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m Model) dispatchConfirmationAction(action string) (Model, tea.Cmd, bool) {
	switch action {
	case "remove-folder":
		if folder, ok := m.selectedFolder(); ok {
			name := folder.Label
			if name == "" {
				name = folder.ID
			}
			m.setTaskSurface(surfaceConfirm)
			m.confirm = &confirmState{
				title:  "Remove folder " + name + "?",
				detail: "The Syncthing folder record will be removed. Files remain on disk.",
				action: action,
				target: folder.ID,
			}
		}
	case "remove-device":
		if device, ok := m.selectedDevice(); ok {
			m.setTaskSurface(surfaceConfirm)
			m.confirm = &confirmState{
				title: "Remove device " + shortID(device.DeviceID) + "?",
				detail: "Device " + device.DeviceID +
					" and all of its folder-sharing memberships will be removed.",
				action: action,
				target: device.DeviceID,
			}
		}
	case "override":
		if folder, ok := m.selectedFolder(); ok {
			m.setTaskSurface(surfaceConfirm)
			m.confirm = &confirmState{
				title:  "Override remote changes for " + folder.ID + "?",
				detail: "Other devices will be overwritten to match this device; remote-only files may be deleted.",
				action: action,
				target: folder.ID,
			}
		}
	case "revert":
		if folder, ok := m.selectedFolder(); ok {
			m.setTaskSurface(surfaceConfirm)
			m.confirm = &confirmState{
				title:  "Revert local changes for " + folder.ID + "?",
				detail: "Local content will be overwritten to match peers; local-only files may be deleted.",
				action: action,
				target: folder.ID,
			}
		}
	case "restart", "shutdown", "upgrade":
		m.setTaskSurface(surfaceConfirm)
		m.confirm = &confirmState{
			title:  strings.ToUpper(action[:1]) + action[1:] + " Syncthing?",
			detail: "The selected daemon will " + action + ".",
			action: action,
		}
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m Model) startOperation(
	name string,
	action func(context.Context) error,
) (Model, tea.Cmd) {
	if m.operation != "" {
		return m, nil
	}
	m.operation = name
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
		defer cancel()
		return operationMsg{
			generation: m.generation,
			name:       name,
			success:    name + " complete",
			err:        action(ctx),
		}
	}
}

type bulkMsg struct {
	generation int64
	name       string
	failures   syncthing.BulkFailures
}

func (m Model) startBulkPause(
	kind syncthing.ResourceKind,
	ids []string,
	paused bool,
) (Model, tea.Cmd) {
	name := "bulk " + string(kind) + " pause"
	return m.startBulk(name, func(ctx context.Context) syncthing.BulkFailures {
		return m.client.SetResourcesPaused(ctx, kind, ids, paused)
	})
}

func (m Model) startBulk(
	name string,
	action func(context.Context) syncthing.BulkFailures,
) (Model, tea.Cmd) {
	m.operation = name
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 2*time.Minute)
		defer cancel()
		return bulkMsg{m.generation, name, action(ctx)}
	}
}

func (m Model) updateBulk(msg bulkMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.name != m.operation {
		return m, nil
	}
	m.operation = ""
	if len(msg.failures) == 0 {
		m.feedback = "Bulk pause change complete"
	} else {
		parts := make([]string, 0, len(msg.failures))
		for id, failure := range msg.failures {
			parts = append(parts, id+": "+failure)
		}
		sort.Strings(parts)
		m.feedback = "Partial failure: " + strings.Join(parts, "; ")
	}
	return m.startHydration()
}

func (m Model) updateConfirm(message tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.confirm == nil {
		return m, nil
	}
	if m.confirm.busy {
		return m, nil
	}
	switch message.String() {
	case "n", "N", "esc":
		m.closeTaskSurface(surfaceConfirm)
	case "y", "Y":
		if strings.HasPrefix(m.confirm.action, "restore-conflict-") {
			action := m.confirm.action
			m.closeTaskSurface(surfaceConfirm)
			return m.restoreConflictAction(action)
		}
		m.confirm.busy = true
		m.operation = "confirm " + m.confirm.action
		return m, m.confirmedActionCmd(*m.confirm)
	}
	return m, nil
}

func (m Model) confirmedActionCmd(confirm confirmState) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 2*time.Minute)
		defer cancel()
		var err error
		switch confirm.action {
		case "remove-folder":
			err = m.client.DeleteResource(ctx, syncthing.ResourceFolder, confirm.target)
		case "remove-device":
			err = m.client.DeleteResource(ctx, syncthing.ResourceDevice, confirm.target)
		case "override":
			err = m.client.Override(ctx, confirm.target)
		case "revert":
			err = m.client.Revert(ctx, confirm.target)
		case "restart", "shutdown", "upgrade":
			err = m.client.SystemAction(ctx, confirm.action)
		}
		return operationMsg{
			generation: m.generation,
			name:       "confirm " + confirm.action,
			success:    strings.ReplaceAll(confirm.action, "-", " ") + " requested",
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
