// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// refreshingFeedback describes in-flight work, so it ends with the hydration.
const refreshingFeedback = "Refreshing"

// savingFeedback refuses to leave an editor whose save is still running.
var savingFeedback = footerNote{text: "Saving: wait for the result before leaving", role: roleWarning}

var restoringFeedback = footerNote{text: "Restoring: wait for the result before leaving", role: roleWarning}

func (m Model) updateKey(key tea.KeyPressMsg) (Model, tea.Cmd) {
	value := key.String()
	if value == "ctrl+c" || (value == "q" && !m.textInputFocused()) {
		if m.editor() != nil && m.editor().saving {
			// Leaving now would cancel the save halfway, with no word on what landed.
			m.feedback = savingFeedback
			return m, nil
		}
		if m.versions() != nil && m.versions().restoring || m.operation == conflictRestore {
			// The user would never learn which files were replaced.
			m.feedback = restoringFeedback
			return m, nil
		}
		if m.editor() != nil && m.editor().dirty() {
			m.editor().discardConfirm = true
			return m, nil
		}
		m.cancel()
		m.quitting = true
		return m, tea.Quit
	}
	if m.first != nil {
		return m.updateFirstStartKey(value)
	}
	if m.task != nil {
		return m.task.updateKey(m, key)
	}
	if updated, command, handled := m.updateFilesKey(key); handled {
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

func (m Model) updateMainKey(value string) (Model, tea.Cmd) {
	switch value {
	case "?":
		m.task = helpTask{}
	case "c":
		if m.updatedAt.IsZero() && m.linkErr != nil {
			m.connectionDetails = !m.connectionDetails
		}
	case "a", "ctrl+p":
		if m.operation != "" {
			m.feedback = footerNote{text: "Wait for the current write before starting another action", role: roleWarning}
			return m, nil
		}
		if value == "a" {
			return m.openContextMenu(), nil
		}
		return m.openGlobalMenu(), nil
	case "1":
		return m.selectTab(m.tabOrder[0])
	case "2":
		return m.selectTab(m.tabOrder[1])
	case "3":
		return m.selectTab(m.tabOrder[2])
	case "tab", "]":
		return m.nextView(1), nil
	case "shift+tab", "[":
		return m.nextView(-1), nil
	case "left", "h":
		return m.moveHorizontal(-1), nil
	case "right", "l":
		return m.moveHorizontal(1), nil
	// macOS keeps ctrl with an arrow for itself.
	case "ctrl+left", "<":
		return m.resizePanes(-2), nil
	case "ctrl+right", ">":
		return m.resizePanes(2), nil
	case "up", "k":
		if m.region == focusMaster {
			m.moveSelection(-1)
		} else if m.region == focusDetail {
			m = m.moveDetail(-1)
		}
	case "down", "j":
		if m.region == focusMaster {
			m.moveSelection(1)
		} else if m.region == focusDetail {
			m = m.moveDetail(1)
		}
	case "enter":
		if m.region == focusMaster {
			m.region, m.detailSection = focusDetail, 0
		} else if m.region == focusDetail {
			return m.useDetail()
		}
	case "ctrl+enter", "o":
		// Inside tmux the key can work although the terminal does not say so.
		m.ctrlEnter = m.ctrlEnter || value == "ctrl+enter"
		return m.openSelected()
	case "esc":
		if m.region == focusDetail {
			m.region = focusMaster
		}
	case "p":
		return m.pauseSelected()
	case "s":
		return m.scanSelected()
	case "r":
		if m.link.ended() {
			m.feedback = footerNote{text: "Restart the TUI to establish a new daemon connection", role: roleWarning}
			return m, nil
		}
		m.feedback = footerNote{text: refreshingFeedback, role: roleMuted}
		m.files.source.forget()
		clear(m.files.lists)
		m.files.info = fileInfo{}
		m.progressDue = true
		return m.startHydration()
	}
	return m, nil
}

// paste puts text into the focused input. It must not become a key press:
// Bubble Tea names a key by its text, so a pasted "ctrl+s" would save.
func (m Model) paste(message tea.PasteMsg) (Model, tea.Cmd) {
	var command tea.Cmd
	switch {
	case m.editor() != nil:
		if editor := m.editor(); !editor.saving && !editor.discardConfirm {
			editor.err = nil
			command = editor.form.paste(message)
		}
	case m.versions() != nil:
		command = m.versionInput(oneLine(message))
	case m.activeTab == conflictsTab:
		m.conflicts.filter, command = m.conflicts.filter.Update(oneLine(message))
		m.keepConflictSelection()
	case m.focus == filesFocus:
		m.files.search, command = m.files.search.Update(oneLine(message))
		updated, search := m.searchSoon()
		return updated, tea.Batch(command, search)
	default:
		m.overviewFilter, command = m.overviewFilter.Update(oneLine(message))
		m.keepSelections()
	}
	return m, command
}

// oneLine drops the line ends around a paste, which often come along and
// would end up as a space in a password. Those inside become spaces.
func oneLine(message tea.PasteMsg) tea.PasteMsg {
	return tea.PasteMsg{Content: strings.Trim(message.Content, "\r\n")}
}

func (m Model) textInputFocused() bool {
	if m.task == nil {
		return m.overviewFilter.Focused() || m.conflicts.filter.Focused() || m.files.search.Focused()
	}
	if m.editor() != nil {
		return m.editor().form != nil && m.editor().form.inputFocused()
	}
	if m.versions() != nil {
		return m.versions().filter.Focused() || m.versions().fromInput.Focused() ||
			m.versions().toInput.Focused()
	}
	return false
}

// nextView goes through the views of a tab. The details belong to one list, so
// both directions lead back there first. A tab with a single view has only that
// and its details.
func (m Model) nextView(delta int) Model {
	switch {
	case m.region == focusDetail:
		m.region = focusMaster
	case m.activeTab != overviewTab:
		m.region, m.detailSection = focusDetail, 0
	default:
		at := wrapIndex(slices.Index(m.viewOrder, m.focus)+delta, len(m.viewOrder))
		m.region, m.focus, m.detailSection = focusMaster, m.viewOrder[at], 0
		m.keepSelections()
	}
	return m
}

// moveHorizontal stays inside the view: between the list and its details.
func (m Model) moveHorizontal(delta int) Model {
	if delta < 0 {
		m.region = focusMaster
	} else if m.region == focusMaster {
		m.region, m.detailSection = focusDetail, 0
	}
	return m
}

func (m Model) updateOverviewKey(key tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	if m.activeTab != overviewTab || m.focus == filesFocus {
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

// leaveFields is for a click: it can leave a search field that still takes the
// keys, although another view is on the screen.
func (m *Model) leaveFields() {
	m.overviewFilter.Blur()
	m.conflicts.filter.Blur()
	m.files.search.Blur()
}

func (m Model) selectTab(tab int) (Model, tea.Cmd) {
	if m.updatedAt.IsZero() {
		return m, nil // no tabs on screen yet, and no folders to search
	}
	if tab != conflictsTab {
		m.stopConflictSearch()
	}
	m.leaveFields()
	if tab != m.activeTab {
		m.region, m.detailSection = focusMaster, 0 // each tab starts at its list
	}
	m.activeTab = tab
	if tab == conflictsTab && (!m.conflicts.loaded || m.conflicts.partial) {
		return m.loadConflicts("")
	}
	return m, nil
}
