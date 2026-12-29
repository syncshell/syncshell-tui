// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/filetree"
)

func (m Model) conflictWorkspaceView(layout screenLayout) string {
	return m.masterDetail(layout, m.conflictMasterView(layout.masterWidth, layout.masterHeight),
		m.overviewDetailView(layout.detailWidth), overviewHeadRows-1)
}

// conflictTitle is the name of the only view here with its filter, and how many
// conflicts there are. In a narrow list only the filter keeps its words.
func (m Model) conflictTitle(width int) string {
	selected := 0
	if m.region == focusDetail {
		selected = -1
	}
	filter := m.conflicts.filter.View()
	if !m.conflicts.filter.Focused() && m.conflicts.filter.Value() == "" {
		filter = m.styles.muted.Render("/ " + m.conflicts.filter.Placeholder)
	}
	groups := m.filteredConflicts()
	title := ""
	for _, form := range []struct{ label, count string }{
		{"View: ", countNoun(len(groups), "conflict")}, {"", countNoun(len(groups), "conflict")}, {"", fmt.Sprint(len(groups))},
	} {
		if m.conflicts.loading {
			form.count = m.loadingSpinner.View() + form.count
		}
		view := segmented(m.styles, form.label, []string{"Filter"}, nil, selected)
		title = edgeCell(" "+view+"  "+filter, form.count+" ", width)
		if ansi.StringWidth(view+filter+form.count)+len("    ")+1 <= width {
			break
		}
	}
	return title
}

// conflictHead is what stands above the list, and ends with the only line if
// there is no list.
func (m Model) conflictHead(width int) (lines []string, listed bool) {
	groups := m.filteredConflicts()
	lines = []string{m.conflictTitle(width), divider(m.styles, width)}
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

// versionTexts tell the versions of a conflict apart, the current file first if
// there is one. Where it is narrow, all of them lose the seconds, then the time.
func (m Model) versionTexts(group conflictdomain.Group, width int) []string {
	var texts []string
	for _, length := range []int{19, 16, 10} {
		texts = texts[:0]
		if group.Current != nil {
			texts = append(texts, m.versionText("Current file", *group.Current, length))
		}
		for index, file := range group.Copies {
			name := "Copy"
			if len(group.Copies) > 1 {
				name = fmt.Sprintf("Copy %d", index+1)
			}
			texts = append(texts, m.versionText(name, file, length))
		}
		if !slices.ContainsFunc(texts, func(text string) bool { return ansi.StringWidth(text) > width }) {
			break
		}
	}
	return texts
}

func (m Model) versionText(name string, file conflictdomain.File, length int) string {
	if !file.Available {
		return fmt.Sprintf("%-12s not on this computer yet", name)
	}
	when := fileTime(file.Modified)
	text := fmt.Sprintf("%-12s %10s  %s", name, formatBytes(file.Bytes), when[:min(length, len(when))])
	if by := m.deviceByShortID(file.By); by != "" {
		text += " by " + by
	}
	return text
}

func (m Model) conflictDetailView(width int) string {
	lines, _ := m.conflictDetails(width)
	return strings.Join(lines, "\n")
}

// pathsUpTo is with how many copies each one still shows its path.
const pathsUpTo = 3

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
	versions := group.Copies
	if group.Current == nil {
		lines = append(lines, m.styles.warning.Render(" Current file  Missing"))
	} else {
		versions = slices.Concat([]conflictdomain.File{*group.Current}, group.Copies)
	}
	for index, text := range m.versionTexts(group, width-2) {
		lines = append(lines, m.styles.text.Render(truncate(" "+text, width-1)))
		if len(group.Copies) > pathsUpTo {
			continue // their names differ only in the time and the device, which stand here
		}
		for _, line := range strings.Split(ansi.Hardwrap(sanitize(versions[index].Path), max(10, width-4), true), "\n") {
			lines = append(lines, "   "+m.styles.muted.Render(line))
		}
	}
	lines = append(lines, "")
	var spans []lineSpan
	for index, action := range m.conflictActions() {
		icons := map[actionKind]string{ // what leaves the TUI has the sign for that
			actionKeepVersion: "check", actionRestoreConflict: "rename",
		}
		icon, style := cmp.Or(icons[action.then], icons[action.kind], "open"), m.styles.accent
		if m.region == focusDetail && m.detailSection == index {
			style = m.styles.selected
		}
		spans = append(spans, lineSpan{len(lines), len(lines) + 1})
		lines = append(lines, style.Render(" "+m.icons.glyph(icon)+" "+action.label))
	}
	if !m.host.Restore && m.host.Reason != "" {
		lines = append(lines, "")
		for _, line := range wrappedLines("Resolving is not possible here: "+m.host.Reason, max(10, width-2)) {
			lines = append(lines, " "+m.styles.muted.Render(line))
		}
	}
	return lines, spans
}
