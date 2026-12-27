// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

const sectionCount = 3

func (m Model) detailKey() string {
	if m.activeTab != overviewTab {
		return ""
	}
	if m.focus == devicesFocus {
		if device, ok := m.selectedDevice(); ok {
			return "device:" + device.DeviceID
		}
		return ""
	}
	if folder, ok := m.selectedFolder(); ok && m.focus == foldersFocus {
		return "folder:" + folder.ID
	}
	return ""
}

func defaultSections(key string) uint8 {
	if strings.HasPrefix(key, "device:") {
		return 0b011
	}
	return 0b001
}

func (m Model) sectionOpen(key string, section int) bool {
	mask, ok := m.disclosures[key]
	if !ok {
		mask = defaultSections(key)
	}
	return mask&(1<<section) != 0
}

func (m *Model) setSectionOpen(open bool) {
	key := m.detailKey()
	if key == "" {
		return
	}
	mask, ok := m.disclosures[key]
	if !ok {
		mask = defaultSections(key)
	}
	bit := uint8(1 << (m.detailSection - len(m.detailActions())))
	if open {
		mask |= bit
	} else {
		mask &^= bit
	}
	m.disclosures[key] = mask
}

func (m *Model) toggleSection() {
	m.setSectionOpen(!m.sectionOpen(m.detailKey(), m.detailSection-len(m.detailActions())))
}

func (m Model) appendDetailSection(
	lines []string,
	key string,
	section int,
	title string,
	rows []string,
) []string {
	open := m.sectionOpen(key, section)
	selected := m.region == focusDetail && m.detailSection == len(m.detailActions())+section
	lines = append(lines, m.sectionTitle(title, open, selected))
	if open {
		lines = append(lines, rows...)
	}
	return lines
}

// detailCount is how many rows of the details can be selected: the actions at
// the top, then the headings.
func (m Model) detailCount() int {
	count := len(m.detailActions())
	if m.focus != filesFocus && m.detailKey() != "" {
		count += sectionCount
	}
	return count
}

// useDetail does what the selected row of the details is for.
func (m Model) useDetail() (Model, tea.Cmd) {
	actions := m.detailActions()
	if m.detailSection < len(actions) {
		return m.dispatchAction(actions[m.detailSection])
	}
	if m.detailSection < m.detailCount() {
		m.toggleSection()
	}
	return m, nil
}

// detailAt finds the selectable row in line y of the details.
func (m Model) detailAt(y, width int) (int, bool) {
	actions, line := len(m.detailActions()), 1
	if m.focus == filesFocus {
		if row, ok := m.chosenFile(); ok {
			line = len(m.fileHead(row, width))
		}
	}
	if y >= line && y < line+actions {
		return y - line, true
	}
	if actions > 0 {
		line += actions + 1
	}
	key := m.detailKey()
	if m.focus == filesFocus || key == "" {
		return 0, false
	}
	var rows [sectionCount][]string
	if m.focus == foldersFocus {
		folder, _ := m.selectedFolder()
		rows = m.folderSections(folder, width)
	} else {
		device, _ := m.selectedDevice()
		rows = m.deviceSections(device, width)
	}
	for section := range sectionCount {
		if y == line {
			return actions + section, true
		}
		line++
		if m.sectionOpen(key, section) {
			line += len(rows[section])
		}
	}
	return 0, false
}
