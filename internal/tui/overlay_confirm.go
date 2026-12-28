// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type confirmState struct {
	title  string
	detail string
	kind   actionKind
	verb   string
	write  func(context.Context) error
	busy   bool

	// The conflict copy to restore: its group and its path in there.
	target string
	path   string
	// The conflict as the question names it, for the version to keep.
	group conflictdomain.Group
}

// askConfirmation opens the prompt for a write acting on the current selection,
// or leaves m unchanged when that selection no longer exists.
func (m Model) askConfirmation(kind actionKind) Model {
	folder, folderOK := m.selectedFolder()
	device, deviceOK := m.selectedDevice()
	confirm := &confirmState{kind: kind}
	switch {
	case kind == actionRemoveFolder && folderOK:
		confirm.title = "Remove folder " + folderName(folder) + "?"
		confirm.detail = "The Syncthing folder record will be removed. Files remain on disk."
		confirm.verb = "remove-folder"
		confirm.write = func(ctx context.Context) error {
			return m.client.DeleteResource(ctx, syncthing.ResourceFolder, folder.ID)
		}
	case kind == actionRemoveDevice && deviceOK:
		confirm.title = "Remove device " + cmp.Or(device.Name, shortID(device.DeviceID)) + "?"
		confirm.detail = "Device " + device.DeviceID +
			" and all of its folder-sharing memberships will be removed."
		confirm.verb = "remove-device"
		confirm.write = func(ctx context.Context) error {
			return m.client.DeleteResource(ctx, syncthing.ResourceDevice, device.DeviceID)
		}
	case kind == actionOverride && folderOK:
		confirm.title = "Override changes for " + folder.ID + "?"
		confirm.detail = "Other devices will be overwritten to match this device; remote-only files may be deleted."
		confirm.verb = "override"
		confirm.write = func(ctx context.Context) error { return m.client.Override(ctx, folder.ID) }
	case kind == actionRevert && folderOK:
		confirm.title = "Revert local changes for " + folder.ID + "?"
		confirm.detail = "Local content will be overwritten to match peers; local-only files may be deleted."
		confirm.verb = "revert"
		confirm.write = func(ctx context.Context) error { return m.client.Revert(ctx, folder.ID) }
	case kind == actionRestart:
		confirm.title = "Restart Syncthing?"
		confirm.detail = "The selected daemon will restart."
		confirm.verb, confirm.write = "restart", m.client.Restart
	case kind == actionShutdown:
		confirm.title = "Shutdown Syncthing?"
		confirm.detail = "The selected daemon will shutdown."
		confirm.verb, confirm.write = "shutdown", m.client.Shutdown
	default:
		return m
	}
	m.task = confirm
	return m
}

func (m Model) updateConfirm(message tea.KeyPressMsg) (Model, tea.Cmd) {
	confirm := m.confirm()
	if confirm.busy {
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
		if confirm.kind == actionKeepVersion {
			m.task = nil
			return m.keepVersionAction(confirm.group, confirm.path)
		}
		started, command := m.startWrite(operationMsg{
			name:    "confirm " + confirm.verb,
			success: strings.ReplaceAll(confirm.verb, "-", " ") + " requested",
			kind:    confirm.kind,
		}, func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, longOperation)
			defer cancel()
			return confirm.write(ctx)
		})
		if command == nil {
			started.task = nil // refused
			return started, nil
		}
		confirm.busy = true
		return started, command
	}
	return m, nil
}

func (m Model) confirmView() string {
	lines := []string{
		m.styles.warning.Render(sanitize(m.confirm().title)),
		"",
	}
	for line := range strings.SplitSeq(m.confirm().detail, "\n") {
		lines = append(lines, sanitize(line))
	}
	lines = append(lines, "", "Press y to confirm or n to cancel.")
	if m.confirm().busy {
		lines[len(lines)-1] = "Applying operation..."
	}
	return strings.Join(lines, "\n")
}
