// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import tea "charm.land/bubbletea/v2"

func (m Model) updateKey(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	value := key.String()
	if value == "ctrl+c" {
		if m.editor != nil && m.editor.area.Value() != m.editor.initialDisplay {
			m.editor.discardConfirm = true
			return m, nil
		}
		m.cancel()
		return m, tea.Quit
	}
	if updated, command, handled := m.updateOverlayKey(key); handled {
		return updated, command
	}
	if updated, command, handled := m.updateConflictKey(key); handled {
		return updated, command
	}
	if updated, command, handled := m.updateNoticeKey(key); handled {
		return updated, command
	}
	return m.updateMainKey(value)
}

func (m Model) updateOverlayKey(key tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	value := key.String()
	if m.editor != nil {
		updated, command := m.updateEditor(key)
		return updated, command, true
	}
	if m.items != nil {
		updated, command := m.updateItemsKey(key)
		return updated, command, true
	}
	if m.versions != nil {
		updated, command := m.updateVersionsKey(key)
		return updated, command, true
	}
	if m.viewer != nil {
		updated, command := m.updateViewerKey(key)
		return updated, command, true
	}
	if m.support != nil {
		updated, command := m.updateSupportKey(key)
		return updated, command, true
	}
	if m.ignored != nil {
		updated, command := m.updateIgnoredKey(key)
		return updated, command, true
	}
	if m.confirm != nil {
		updated, command := m.updateConfirm(key)
		return updated, command, true
	}
	if m.menu != nil {
		updated, command := m.updateMenu(key)
		return updated, command, true
	}
	if m.help {
		if value == "q" {
			m.cancel()
			return m, tea.Quit, true
		}
		if value == "?" || value == "esc" {
			m.help = false
		}
		return m, nil, true
	}
	return m, nil, false
}

func (m Model) updateMainKey(value string) (tea.Model, tea.Cmd) {
	switch value {
	case "q":
		m.cancel()
		return m, tea.Quit
	case "?":
		m.help = true
	case "a":
		if m.operation != "" {
			m.feedback = "Wait for the current write before starting another action"
			return m, nil
		}
		m = m.openContextMenu()
	case "g":
		if m.operation != "" {
			m.feedback = "Wait for the current write before starting another action"
			return m, nil
		}
		m = m.openGlobalMenu()
	case "1":
		return m.selectTab(overviewTab)
	case "2":
		return m.selectTab(conflictsTab)
	case "3":
		return m.selectTab(notificationsTab)
	case "tab":
		if m.activeTab == overviewTab {
			m.focus = (m.focus + 1) % 2
		}
	case "shift+tab":
		if m.activeTab == overviewTab {
			m.focus = (m.focus + 1) % 2
		}
	case "up", "k":
		m.moveSelection(-1)
	case "down", "j":
		m.moveSelection(1)
	case "p":
		return m.pauseSelected()
	case "s":
		return m.scanSelected()
	case "r":
		if m.reconnectRequired || m.shutdownComplete {
			m.feedback = "Restart the TUI to establish a new daemon connection"
			return m, nil
		}
		m.feedback = "Refreshing"
		return m.startHydration()
	}
	return m, nil
}

func (m Model) selectTab(tab int) (tea.Model, tea.Cmd) {
	if m.activeTab == conflictsTab && tab != conflictsTab && m.conflicts.loading {
		m.closeViewContext()
		m.conflicts.loading = false
		m.conflicts.requestID++
	}
	m.activeTab = tab
	if tab == conflictsTab && !m.conflicts.loaded {
		return m.loadConflicts("")
	}
	return m, nil
}
