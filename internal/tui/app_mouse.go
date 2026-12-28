// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m Model) updateMouseClick(message tea.MouseClickMsg) (Model, tea.Cmd) {
	if message.Button != tea.MouseLeft || m.updatedAt.IsZero() {
		return m, nil
	}
	if m.editor() != nil {
		return m.updateEditorMouse(message)
	}
	if m.task != nil {
		return m, nil
	}
	message.Y -= m.bannerShift()
	if message.Y == 2 {
		if tab, ok := m.tabAt(message.X); ok {
			m.region = focusMaster
			return m.selectTab(tab)
		}
	}
	if message.Y < 4 {
		return m, nil
	}
	layout := m.screenLayout(true)
	bodyY := message.Y - 4
	onDetail := m.region == focusDetail // the only pane in a narrow terminal
	switch layout.mode {
	case layoutWide:
		onDetail = message.X > layout.masterWidth
	case layoutStacked:
		if onDetail = bodyY > layout.masterHeight; onDetail {
			bodyY -= layout.masterHeight + 1
		} else if bodyY == layout.masterHeight {
			return m, nil // the line between them
		}
	}
	if onDetail {
		m.region = focusDetail
		if section, ok := m.detailAt(bodyY-overviewHeadRows, layout.detailWidth); ok {
			m.detailSection = section
			return m.useDetail()
		}
		return m, nil
	}
	if message.X >= layout.masterWidth {
		return m, nil
	}
	switch m.activeTab {
	case conflictsTab:
		return m.clickConflict(bodyY, layout), nil
	case notificationsTab:
		return m.clickNotice(bodyY-overviewHeadRows, layout.masterHeight-overviewHeadRows), nil
	}
	if bodyY == 0 {
		return m.clickOverviewSelector(message.X)
	}
	head := m.overviewListRows()
	if bodyY < head {
		return m, nil
	}
	if m.focus == filesFocus {
		return m.clickFile(message.X, bodyY-head, layout.masterHeight-head), nil
	}
	rows := m.folderMasterRows(layout.masterWidth)
	selected := m.folderID
	if m.focus == devicesFocus {
		rows = m.deviceMasterRows(layout.masterWidth)
		selected = m.deviceID
	}
	rows = visibleMasterRows(rows, selected, max(1, layout.masterHeight-head))
	index := bodyY - head
	if index >= len(rows) || rows[index].id == "" {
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
	formY := message.Y - 4 - m.bannerShift()
	if m.editor().err != nil {
		formY -= 2
	}
	return m, m.editor().form.click(message.X, formY, m.formHeight())
}

func (m Model) tabAt(x int) (int, bool) {
	column := 0
	for index, label := range m.mainTabLabels() {
		width := ansi.StringWidth(" " + label + " ")
		if x >= column && x < column+width {
			return m.tabOrder[index], true
		}
		column += width + 1
	}
	return 0, false
}

func (m Model) clickOverviewSelector(x int) (Model, tea.Cmd) {
	row := m.viewsFor(m.screenLayout(true).masterWidth)
	column := ansi.StringWidth(" " + row.label)
	for index, view := range m.viewOrder {
		width := ansi.StringWidth(overviewViews[view])
		if row.counts[index] != "" {
			width += ansi.StringWidth(" (" + row.counts[index] + ")")
		}
		if m.focus == view && m.region == focusMaster {
			width += 2
		}
		if x >= column && x < column+width {
			m.leaveFields()
			m.focus, m.region, m.detailSection = view, focusMaster, 0
			m.keepSelections()
			return m, nil
		}
		column += width + len(row.gap)
	}
	return m, nil
}

func (m Model) clickConflict(y int, layout screenLayout) Model {
	head, listed := m.conflictHead(layout.masterWidth)
	groups := m.visibleConflicts(layout.masterHeight - len(head))
	if at := y - len(head); listed && at >= 0 && at < len(groups) {
		m.conflicts.selected, m.region, m.detailSection = groups[at].ID, focusMaster, 0
	}
	return m
}

func (m Model) clickNotice(y, height int) Model {
	notices := m.notices()
	selected := slices.IndexFunc(notices, func(item notice) bool { return item.id == m.noticeID })
	visible, _ := visibleSlice(notices, max(0, selected), max(1, height))
	if y >= 0 && y < len(visible) {
		m.noticeID, m.region, m.detailSection = visible[y].id, focusMaster, 0
	}
	return m
}

// clickFile chooses a row; on the arrow of a directory it folds, too.
func (m Model) clickFile(x, y, height int) Model {
	rows := m.fileRows()
	visible, start := visibleSlice(rows, max(0, chosenRow(rows, m.files.chosen)), max(1, height))
	if y >= len(visible) || rows[start+y].note != "" {
		return m
	}
	row := rows[start+y]
	m.region = focusMaster
	m.chooseFile(row.key)
	if arrow := 3 + 2*row.depth; row.entry.Dir && x >= arrow && x <= arrow+1 {
		m.foldFile(row.key, row.open)
	}
	return m
}
