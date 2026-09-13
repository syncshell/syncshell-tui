// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import tea "charm.land/bubbletea/v2"

func (m Model) updateKey(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	value := key.String()
	if value == "ctrl+c" {
		if m.editor != nil && m.editor.dirty() {
			m.editor.discardConfirm = true
			return m, nil
		}
		m.cancel()
		return m, tea.Quit
	}
	if value == "q" && !m.textInputFocused() {
		m.cancel()
		return m, tea.Quit
	}
	if updated, command, handled := m.updateOverlayKey(key); handled {
		return updated, command
	}
	if updated, command, handled := m.updateOverviewKey(key); handled {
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
	switch m.surface {
	case surfaceEditor:
		updated, command := m.updateEditor(key)
		return updated, command, true
	case surfaceItems:
		updated, command := m.updateItemsKey(key)
		return updated, command, true
	case surfaceVersions:
		updated, command := m.updateVersionsKey(key)
		return updated, command, true
	case surfaceViewer:
		updated, command := m.updateViewerKey(key)
		return updated, command, true
	case surfaceSupport:
		updated, command := m.updateSupportKey(key)
		return updated, command, true
	case surfaceIgnored:
		updated, command := m.updateIgnoredKey(key)
		return updated, command, true
	case surfaceConfirm:
		updated, command := m.updateConfirm(key)
		return updated, command, true
	case surfaceMenu:
		updated, command := m.updateMenu(key)
		return updated, command, true
	case surfaceHelp:
		if value == "?" || value == "esc" {
			m.closeTaskSurface(surfaceHelp)
		}
		return m, nil, true
	}
	return m, nil, false
}

func (m Model) updateMainKey(value string) (tea.Model, tea.Cmd) {
	switch value {
	case "?":
		m.setTaskSurface(surfaceHelp)
	case "c":
		if m.updatedAt.IsZero() && m.err != nil {
			m.connectionDetails = !m.connectionDetails
		}
	case "a":
		if m.operation != "" {
			m.feedback = "Wait for the current write before starting another action"
			return m, nil
		}
		m = m.openContextMenu()
	case "ctrl+p":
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
		m.region = focusMaster
		return m.selectTab(wrapIndex(m.activeTab+1, 3))
	case "shift+tab":
		m.region = focusMaster
		return m.selectTab(wrapIndex(m.activeTab-1, 3))
	case "left", "h":
		return m.moveHorizontal(-1)
	case "right", "l":
		return m.moveHorizontal(1)
	case "up", "k":
		if m.region == focusMaster {
			m.moveSelection(-1)
		} else if m.region == focusDetail && m.activeTab == overviewTab {
			m.detailSection = wrapIndex(m.detailSection-1, sectionCount)
		}
	case "down", "j":
		if m.region == focusMaster {
			m.moveSelection(1)
		} else if m.region == focusDetail && m.activeTab == overviewTab {
			m.detailSection = wrapIndex(m.detailSection+1, sectionCount)
		}
	case "enter":
		if m.region == focusMaster || m.region == focusSelector {
			m.region = focusDetail
		} else if m.region == focusDetail && m.activeTab == overviewTab {
			m.toggleSection()
		}
	case "esc":
		if m.region == focusDetail {
			m.region = focusMaster
		}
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

func (m Model) textInputFocused() bool {
	if m.overviewFilter.Focused() || m.conflicts.filter.Focused() {
		return true
	}
	if m.editor != nil && m.editor.form != nil && m.editor.form.inputFocused() {
		return true
	}
	if m.support != nil && m.support.input.Focused() {
		return true
	}
	if m.versions != nil {
		return m.versions.filter.Focused() || m.versions.fromInput.Focused() ||
			m.versions.toInput.Focused()
	}
	return false
}

func (m Model) moveHorizontal(delta int) (tea.Model, tea.Cmd) {
	if m.region == focusTabs {
		return m.selectTab(wrapIndex(m.activeTab+delta, 3))
	}
	if m.activeTab == overviewTab &&
		(m.region == focusSelector || m.region == focusMaster) {
		m.focus = wrapIndex(m.focus+delta, 2)
		m.detailSection = 0
		m.keepSelections()
		return m, nil
	}
	if m.activeTab == overviewTab && m.region == focusDetail {
		m.setSectionOpen(delta > 0)
		return m, nil
	}
	return m, nil
}

func (m Model) updateOverviewKey(key tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	if m.activeTab != overviewTab {
		return m, nil, false
	}
	value := key.String()
	if m.overviewFilter.Focused() {
		switch value {
		case "esc", "enter":
			m.overviewFilter.Blur()
			m.keepSelections()
			return m, nil, true
		default:
			var command tea.Cmd
			m.overviewFilter, command = m.overviewFilter.Update(key)
			m.keepSelections()
			return m, command, true
		}
	}
	if value == "/" {
		m.region = focusMaster
		return m, m.overviewFilter.Focus(), true
	}
	return m, nil, false
}

func (m Model) selectTab(tab int) (tea.Model, tea.Cmd) {
	if m.activeTab == conflictsTab && tab != conflictsTab && m.conflicts.loading {
		m.closeViewContext()
		m.conflicts.loading = false
		m.conflicts.requestID++
	}
	m.activeTab = tab
	if m.region == focusSelector && tab != overviewTab {
		m.region = focusMaster
	}
	if tab == conflictsTab && !m.conflicts.loaded {
		return m.loadConflicts("")
	}
	return m, nil
}
