// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/filetree"
)

func (m Model) conflictWorkspaceView(layout screenLayout) string {
	return m.masterDetail(layout, m.conflictMasterView(layout.masterWidth, layout.bodyHeight),
		m.overviewDetailView(layout.detailWidth), overviewHeadRows-1)
}

// conflictHeadRest is what the head has beside the filter, and conflictHeadWidth
// what the list needs to show all of it.
const (
	conflictHeadRest  = " View: [Filter]   999 conflicts "
	conflictHeadWidth = len(conflictHeadRest) + len("/ name or folder")
)

// conflictView is the name of the only view here. Its filter always shows; the
// hint for it gives way in a narrow list.
func (m Model) conflictView(room int) string {
	selected := 0
	if m.region == focusDetail {
		selected = -1
	}
	view := segmented(m.styles, "View: ", []string{"Filter"}, nil, selected) + "  "
	if m.conflicts.filter.Focused() || m.conflicts.filter.Value() != "" {
		return view + m.conflicts.filter.View()
	}
	hint := "/ " + m.conflicts.filter.Placeholder
	if ansi.StringWidth(view+hint) > room {
		hint = "/"
	}
	return view + m.styles.muted.Render(hint)
}

// conflictHead is what stands above the list, and ends with the only line if
// there is no list.
func (m Model) conflictHead(width int) (lines []string, listed bool) {
	groups := m.filteredConflicts()
	count := countNoun(len(groups), "conflict")
	if m.conflicts.loading {
		count = m.loadingSpinner.View() + count
	}
	lines = []string{edgeCell(" "+m.conflictView(width-ansi.StringWidth(count)-4), count+" ", width), divider(m.styles, width)}
	if m.conflicts.loading && len(groups) == 0 {
		what := "Looking for conflict copies"
		if files := m.fileCount(); files != "" {
			what += " in " + files + " files"
		}
		return append(lines, " "+m.styles.text.Render(what)), false
	}
	unchecked := m.conflicts.errors
	switch {
	case len(unchecked) == 1:
		lines = append(lines, m.styles.warning.Render(fitCell(" Not checked: "+sanitize(unchecked[0]), width)))
	case len(unchecked) > 1:
		lines = append(lines, m.styles.warning.Render(fitCell(fmt.Sprintf(" %d folders not checked: %s",
			len(unchecked), sanitize(strings.Join(unchecked, ", "))), width)))
	}
	if len(groups) > 0 {
		return lines, true
	}
	message := "No sync conflicts found"
	if len(unchecked) > 0 {
		message = "No sync conflicts in the other folders"
	}
	if !m.conflicts.loaded {
		message = "Conflict index has not been loaded"
	} else if m.conflicts.filter.Value() != "" {
		message = "No conflicts match the filter"
	}
	return append(lines, " "+message), false
}

// visibleConflicts are the rows of the list that fit below its head.
func (m Model) visibleConflicts(limit int) []conflictdomain.Group {
	groups := m.filteredConflicts()
	selected := slices.IndexFunc(groups, func(group conflictdomain.Group) bool { return group.ID == m.conflicts.selected })
	visible, _ := visibleSlice(groups, max(0, selected), max(1, limit))
	return visible
}

func (m Model) conflictMasterView(width, height int) string {
	lines, listed := m.conflictHead(width)
	if !listed {
		return strings.Join(lines, "\n")
	}
	for _, group := range m.visibleConflicts(height - len(lines)) {
		icon, state := "file", "1 copy"
		if len(group.Copies) > 1 {
			state = fmt.Sprintf("%d copies", len(group.Copies))
		}
		if group.Current == nil {
			icon, state = "triangle-alert", "Missing · "+state
		}
		room := max(8, width-ansi.StringWidth(state)-8)
		name := truncate(sanitize(path.Base(group.Path)), room)
		if folder := "  " + sanitize(group.FolderName); ansi.StringWidth(name+folder) <= room {
			name += m.styles.muted.Render(folder)
		}
		line := edgeCell("   "+m.icon(icon)+" "+name, state+" ", width)
		if group.ID == m.conflicts.selected {
			line = m.selectedRow(line, width)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// versionText is what tells one version from another.
func (m Model) versionText(name string, file conflictdomain.File) string {
	if !file.Available {
		return fmt.Sprintf("%-12s not on this computer yet", name)
	}
	text := fmt.Sprintf("%-12s %10s  %s", name, formatBytes(file.Bytes), fileTime(file.Modified))
	if by := m.deviceByShortID(file.By); by != "" {
		text += "  by " + by
	}
	return text
}

func (m Model) conflictDetailView(width int) string {
	lines, _ := m.conflictDetails(width)
	return strings.Join(lines, "\n")
}

// conflictDetails are the lines and which of them belong to conflictActions.
func (m Model) conflictDetails(width int) ([]string, []lineSpan) {
	group, ok := m.selectedConflict()
	if !ok {
		return []string{m.styles.muted.Render(" Select a conflict")}, nil
	}
	lines := m.fileHead(fileRow{
		key: fileKey{folder: group.FolderID, path: group.Path}, entry: filetree.Entry{Name: path.Base(group.Path)},
	}, width)
	explain := "Changed on two devices, and Syncthing kept both."
	if group.Current == nil {
		explain = "The file itself is gone, only copies are left."
	}
	for _, line := range wrappedLines(explain, max(10, width-2)) {
		lines = append(lines, " "+m.styles.text.Render(line))
	}
	lines = append(lines, "")
	var spans []lineSpan
	add := func(line string, style lipgloss.Style) {
		if m.region == focusDetail && m.detailSection == len(spans) {
			style = m.styles.selected
		}
		spans = append(spans, lineSpan{len(lines), len(lines) + 1})
		lines = append(lines, style.Render(line))
	}
	version := func(name string, file conflictdomain.File) {
		add(truncate(" "+m.versionText(name, file), width-1), m.styles.text)
	}
	if group.Current == nil {
		lines = append(lines, m.styles.warning.Render(" Current file  Missing"))
	} else {
		version("Current file", *group.Current)
	}
	for index, file := range group.Copies {
		name := "Copy"
		if len(group.Copies) > 1 {
			name = fmt.Sprintf("Copy %d", index+1)
		}
		version(name, file)
	}
	lines = append(lines, "")
	for _, action := range m.conflictActions()[len(spans):] {
		icons := map[actionKind]string{ // what leaves the TUI has the sign for that
			actionKeepVersion: "check", actionRestoreConflict: "rename", actionCompareConflict: "compare",
		}
		icon := cmp.Or(icons[action.then], icons[action.kind], "open")
		add(" "+m.icons.glyph(icon)+" "+action.label, m.styles.accent)
	}
	if !m.host.Restore && m.host.Reason != "" {
		lines = append(lines, "")
		for _, line := range wrappedLines("Resolving is not possible here: "+m.host.Reason, max(10, width-2)) {
			lines = append(lines, " "+m.styles.muted.Render(line))
		}
	}
	return lines, spans
}
