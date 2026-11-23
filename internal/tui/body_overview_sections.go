// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import "strings"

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
	if folder, ok := m.selectedFolder(); ok {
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
	bit := uint8(1 << m.detailSection)
	if open {
		mask |= bit
	} else {
		mask &^= bit
	}
	m.disclosures[key] = mask
}

func (m *Model) toggleSection() {
	m.setSectionOpen(!m.sectionOpen(m.detailKey(), m.detailSection))
}

func (m Model) appendDetailSection(
	lines []string,
	key string,
	section int,
	title string,
	rows []string,
) []string {
	open := m.sectionOpen(key, section)
	selected := m.region == focusDetail && m.detailSection == section
	lines = append(lines, m.sectionTitle(title, open, selected))
	if open {
		lines = append(lines, rows...)
	}
	return lines
}

func (m Model) detailSectionAt(y, width int) (int, bool) {
	if y < 1 {
		return 0, false
	}
	key := m.detailKey()
	var rows [sectionCount][]string
	if m.focus == foldersFocus {
		folder, ok := m.selectedFolder()
		if !ok {
			return 0, false
		}
		status := m.snapshot.FolderStatus[folder.ID]
		rows = [sectionCount][]string{
			m.folderActivityRows(folder, status, width),
			m.folderConfigurationRows(folder, width),
			m.folderInformationRows(folder, width),
		}
	} else {
		device, ok := m.selectedDevice()
		if !ok {
			return 0, false
		}
		rows = [sectionCount][]string{
			m.remoteActivityRows(device, width),
			m.remoteConnectivityRows(device, width),
			m.remoteInformationRows(device, width),
		}
		if device.DeviceID == m.snapshot.System.MyID {
			rows = [sectionCount][]string{
				m.localActivityRows(width),
				m.localConnectivityRows(width),
				m.localInformationRows(width),
			}
		}
	}
	line := 1
	for section := range sectionCount {
		if y == line {
			return section, true
		}
		line++
		if m.sectionOpen(key, section) {
			line += len(rows[section])
		}
	}
	return 0, false
}
