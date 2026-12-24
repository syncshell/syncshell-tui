// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m Model) updateMouseClick(message tea.MouseClickMsg) (Model, tea.Cmd) {
	if message.Button != tea.MouseLeft ||
		m.updatedAt.IsZero() || m.width < minimumWidth || m.height < minimumHeight {
		return m, nil
	}
	if m.editor() != nil {
		return m.updateEditorMouse(message)
	}
	if m.task != nil {
		return m, nil
	}
	if message.Y == 2 {
		if tab, ok := m.tabAt(message.X); ok {
			m.region = focusTabs
			return m.selectTab(tab)
		}
	}
	if m.activeTab != overviewTab || message.Y < 4 {
		return m, nil
	}
	layout := m.screenLayout(true)
	bodyY := message.Y - 4
	masterWidth := layout.width
	if layout.mode == layoutWide {
		masterWidth = layout.masterWidth
		if message.X > layout.masterWidth {
			m.region = focusDetail
			if section, ok := m.detailSectionAt(bodyY, layout.detailWidth); ok {
				m.detailSection = section
				m.toggleSection()
			}
			return m, nil
		}
	}
	if message.X >= masterWidth {
		return m, nil
	}
	if bodyY == 0 {
		return m.clickOverviewSelector(message.X)
	}
	if bodyY == 1 {
		return m, nil
	}
	rows := m.folderMasterRows(masterWidth)
	selected := m.folderID
	if m.focus == devicesFocus {
		rows = m.deviceMasterRows(masterWidth)
		selected = m.deviceID
	}
	rows = visibleMasterRows(rows, selected, max(1, layout.bodyHeight-2))
	index := bodyY - 2
	if index < 0 || index >= len(rows) || rows[index].id == "" {
		return m, nil
	}
	m.region = focusMaster
	if m.focus == devicesFocus {
		m.deviceID = rows[index].id
	} else {
		m.folderID = rows[index].id
	}
	return m, nil
}

func (m Model) updateEditorMouse(message tea.MouseClickMsg) (Model, tea.Cmd) {
	if m.editor().loading || m.editor().saving || m.editor().form == nil || m.editor().discardConfirm {
		return m, nil
	}
	formY := message.Y - 4
	if m.editor().err != nil {
		formY -= 2
	}
	return m, m.editor().form.click(message.X, formY)
}

func (m Model) tabAt(x int) (int, bool) {
	column := 0
	for index, label := range m.mainTabLabels() {
		width := ansi.StringWidth(" " + label + " ")
		if x >= column && x < column+width {
			return index, true
		}
		column += width + 1
	}
	return 0, false
}

func (m Model) clickOverviewSelector(x int) (Model, tea.Cmd) {
	const prefixWidth = 7
	counts := m.overviewCountLabels()
	folderWidth := ansi.StringWidth("Folders (" + counts[0] + ")")
	if m.focus == foldersFocus {
		folderWidth += 2
	}
	if x >= prefixWidth && x < prefixWidth+folderWidth {
		m.focus = foldersFocus
		m.region = focusSelector
		m.keepSelections()
		return m, nil
	}
	deviceStart := prefixWidth + folderWidth + 1
	deviceWidth := ansi.StringWidth("Devices (" + counts[1] + ")")
	if m.focus == devicesFocus {
		deviceWidth += 2
	}
	if x >= deviceStart && x < deviceStart+deviceWidth {
		m.focus = devicesFocus
		m.region = focusSelector
		m.keepSelections()
	}
	return m, nil
}
