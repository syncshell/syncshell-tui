// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const sectionCount = 3

// detailKey is the kind of thing that the details are about. What is folded for
// one folder is folded for all, or 91 folders would take 91 times the work.
func (m Model) detailKey() string {
	if m.activeTab != overviewTab {
		return ""
	}
	if _, ok := m.selectedDevice(); ok && m.focus == devicesFocus {
		return "device"
	}
	if _, ok := m.selectedFolder(); ok && m.focus == foldersFocus {
		return "folder"
	}
	return ""
}

// sectionName is a word in a file, so it stays when the headings change.
func sectionName(key string, section int) string {
	return key + "-" + [sectionCount]string{"activity", "settings", "information"}[section]
}

// sectionOpen is true until somebody folds it: they are short, and what is
// hidden gets missed.
func (m Model) sectionOpen(key string, section int) bool {
	return !m.memory.Folded[sectionName(key, section)]
}

func (m *Model) toggleSection() {
	name := sectionName(m.detailKey(), m.detailSection-len(m.detailActions()))
	if m.memory.Folded[name] {
		delete(m.memory.Folded, name)
	} else {
		m.memory.Folded[name] = true
	}
	if err := m.memory.write(m.memoryPath); err != nil {
		m.feedback = footerNote{text: "Folded only until you quit: " + err.Error(), role: roleWarning}
	}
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
// the top, then the headings. A file has no headings; each line that does not
// fit is one more step down.
func (m Model) detailCount() int {
	count := len(m.detailActions())
	if row, ok := m.chosenFile(); m.onFiles() && ok && row.top {
		return count + treeSteps
	}
	if m.onFiles() || m.activeTab == notificationsTab {
		lines, height := m.detailLines()
		return max(1, count) + max(0, len(lines)-height)
	}
	if m.detailKey() != "" {
		count += sectionCount
	}
	if m.codeRow() >= 0 {
		count += 2 // the code, closed and open
	}
	return count
}

// codeRow is the closed row of the QR code in the details of a folder, or -1.
// The code has one more step: it opens with enter or with another step down, and
// closes behind one.
func (m Model) codeRow() int {
	if m.activeTab != overviewTab {
		return -1
	}
	if row, ok := m.chosenFile(); m.focus == filesFocus && ok && row.top {
		return len(m.detailActions()) + treeCode
	}
	if m.detailKey() == "folder" {
		return len(m.detailActions()) + sectionCount
	}
	return -1
}

func (m Model) codeOpen() bool {
	row := m.codeRow()
	return m.region == focusDetail && row >= 0 && m.detailSection == row+1
}

// codeLines are the row of the QR code, and the code while it is open.
func (m Model) codeLines(width int) []string {
	title := m.icons.glyph("qr") + " QR code"
	if row := m.codeRow(); m.region != focusDetail || m.detailSection != row && !m.codeOpen() {
		return []string{" " + m.icon("qr") + " " + m.styles.info.Render("QR code")}
	}
	lines := []string{m.styles.selected.Render(" " + title)}
	if m.codeOpen() {
		lines[0] += m.styles.muted.Render("  device ID of " + m.instanceName())
		lines = append(lines, m.deviceCode(width)...)
	}
	return lines
}

// detailLines are all lines of the details, and how many of them fit.
func (m Model) detailLines() (lines []string, height int) {
	layout := m.screenLayout(true)
	view := m.folderDetailView
	switch {
	case m.activeTab == conflictsTab:
		view = m.conflictDetailView
	case m.activeTab == notificationsTab:
		view = m.notificationDetailView
	case m.focus == devicesFocus:
		view = m.deviceDetailView
	case m.focus == filesFocus:
		view = m.fileDetailView
	}
	lines = strings.Split(view(layout.detailWidth), "\n")
	if m.height == 0 {
		return lines, len(lines) // no window yet
	}
	return lines, max(1, layout.detailHeight-overviewHeadRows)
}

// detailScroll is the first line that shows, so that the chosen row and what
// belongs to it are on the screen. At both ends one line says how much is cut.
func (m Model) detailScroll(count, height, width int) int {
	last := count - height
	if last <= 0 || m.region != focusDetail {
		return 0
	}
	if m.onFiles() && m.treeStep() < 0 || m.activeTab == notificationsTab {
		return max(0, min(last, m.detailSection-max(1, len(m.detailActions()))+1))
	}
	spans := m.detailSpans(width)
	if m.detailSection >= len(spans) {
		return 0
	}
	chosen := spans[m.detailSection]
	for first := range last + 1 {
		from, to := first, first+height
		if first > 0 {
			from++
		}
		if first < last {
			to--
		}
		if chosen.from >= from && chosen.to <= to {
			return first
		}
	}
	return min(last, max(0, chosen.from-1)) // too long: from its heading on
}

func (m Model) detailWindow(width int) string {
	lines, height := m.detailLines()
	first := m.detailScroll(len(lines), height, width)
	if len(lines) <= height {
		return strings.Join(lines, "\n")
	}
	shown := slices.Clone(lines[first : first+height])
	more := func(hidden int) string { return m.styles.muted.Render(fmt.Sprintf(" … %d more", hidden)) }
	if first > 0 {
		shown[0] = more(first + 1)
	}
	if below := len(lines) - first - height; below > 0 {
		shown[height-1] = more(below + 1)
	}
	return strings.Join(shown, "\n")
}

// moveDetail goes to the next row of the details. Up from the open code leads
// past its closed row, and around the end the code stays closed.
func (m Model) moveDetail(delta int) Model {
	count := m.detailCount()
	open := m.codeOpen()
	m.detailSection = wrapIndex(m.detailSection+delta, count)
	if delta < 0 && (open || m.codeOpen()) {
		m.detailSection--
	}
	return m
}

// useDetail does what the selected row of the details is for.
func (m Model) useDetail() (Model, tea.Cmd) {
	actions := m.detailActions()
	if m.detailSection < len(actions) {
		return m.dispatchAction(actions[m.detailSection])
	}
	switch row := m.codeRow(); {
	case row >= 0 && m.detailSection == row:
		m.detailSection++
	case m.codeOpen():
		m.detailSection--
	case m.activeTab == overviewTab && !m.onFiles() && m.detailSection < len(actions)+sectionCount && m.detailKey() != "":
		m.toggleSection()
	}
	return m, nil
}

// lineSpan is a selectable row with the lines that belong to it.
type lineSpan struct{ from, to int }

func (m Model) detailSpans(width int) []lineSpan {
	if m.activeTab == conflictsTab {
		_, spans := m.conflictDetails(width)
		return spans
	}
	if m.onFiles() {
		_, spans := m.fileDetails(width)
		return spans
	}
	line := 1
	var spans []lineSpan
	for range m.detailActions() {
		spans = append(spans, lineSpan{line, line + 1})
		line++
	}
	if len(spans) > 0 {
		line++ // the empty line below them
	}
	key := m.detailKey()
	if key == "" {
		return spans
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
		span := lineSpan{line, line + 1}
		if m.sectionOpen(key, section) {
			span.to += len(rows[section])
		}
		spans = append(spans, span)
		line = span.to
	}
	if m.codeRow() >= 0 {
		spans = append(spans, lineSpan{line, line + 1}, lineSpan{line, line + len(m.codeLines(width))})
	}
	return spans
}

// detailAt finds the selectable row in line y of the details.
func (m Model) detailAt(y, width int) (int, bool) {
	lines, height := m.detailLines()
	first := m.detailScroll(len(lines), height, width)
	if y == 0 && first > 0 || y == height-1 && first+height < len(lines) {
		return 0, false // only says how much is cut
	}
	line := first + y
	index := slices.IndexFunc(m.detailSpans(width), func(span lineSpan) bool { return span.from == line })
	return index, index >= 0
}
