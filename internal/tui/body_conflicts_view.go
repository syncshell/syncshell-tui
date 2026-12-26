// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"strings"
)

func (m Model) conflictWorkspaceView(layout screenLayout) string {
	master := m.conflictMasterView(layout.masterWidth, layout.bodyHeight)
	detail := m.conflictDetailView(layout.detailWidth, layout.bodyHeight)
	if layout.mode == layoutWide {
		return joinPanes(m.styles, master, detail, layout)
	}
	if m.region == focusDetail {
		return fillBlock(detail, layout.width, layout.bodyHeight)
	}
	return fillBlock(master, layout.width, layout.bodyHeight)
}

func (m Model) conflictMasterView(width, height int) string {
	filter := m.conflicts.filter.View()
	if !m.conflicts.filter.Focused() && m.conflicts.filter.Value() == "" {
		filter = m.styles.muted.Render("/ filter")
	}
	groups := m.filteredConflicts()
	lines := []string{edgeCell(" Filter: "+filter,
		fmt.Sprintf("%d conflicts ", len(groups)), width)}
	if m.conflicts.loading {
		return strings.Join(append(lines,
			" "+m.loadingSpinner.View()+" Loading conflict index"), "\n")
	}
	unchecked := m.conflicts.errors
	switch {
	case len(unchecked) == 1:
		lines = append(lines, m.styles.warning.Render(fitCell(" Not checked: "+sanitize(unchecked[0]), width)))
	case len(unchecked) > 1:
		lines = append(lines, m.styles.warning.Render(fitCell(fmt.Sprintf(" %d folders not checked: %s",
			len(unchecked), sanitize(strings.Join(unchecked, ", "))), width)))
	}
	if len(groups) == 0 {
		message := "No sync conflicts found"
		if len(unchecked) > 0 {
			message = "No sync conflicts in the other folders"
		}
		if !m.conflicts.loaded {
			message = "Conflict index has not been loaded"
		} else if m.conflicts.filter.Value() != "" {
			message = "No conflicts match the filter"
		}
		return strings.Join(append(lines, " "+message), "\n")
	}
	selected := 0
	for index, group := range groups {
		if group.ID == m.conflicts.selected {
			selected = index
		}
	}
	visible, _ := visibleSlice(groups, selected, max(1, height-len(lines)))
	for _, group := range visible {
		current := "Present"
		iconName := "file"
		if group.Current == nil {
			current = "Missing"
			iconName = "triangle-alert"
		}
		left := "   " + m.icon(iconName) + " " + sanitize(group.FolderName) + " / " +
			sanitize(group.Path)
		line := edgeCell(left,
			fmt.Sprintf("%s · %d ", current, len(group.Copies)), width)
		if group.ID == m.conflicts.selected {
			plainLeft := "   " + m.icons.glyph(iconName) + " " +
				sanitize(group.FolderName) + " / " + sanitize(group.Path)
			line = edgeCell(plainLeft,
				fmt.Sprintf("%s · %d ", current, len(group.Copies)), width)
			line = m.styles.selected.Render(fitCell(
				" "+m.icons.glyph("selected")+" "+strings.TrimLeft(line, " "), width))
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (m Model) conflictDetailView(width, height int) string {
	lines := []string{" " + m.styles.accent.Render("Conflict details")}
	group, ok := m.selectedConflict()
	if !ok {
		lines = append(lines, m.styles.muted.Render(" Select a conflict"))
		return fillBlock(strings.Join(lines, "\n"), width, height)
	}
	lines = append(lines,
		" "+m.styles.accent.Render(sanitize(group.FolderName)),
		m.topLevelFieldRow(m.icon("folder-open"), "Location", sanitize(group.Path), width))
	if group.Current == nil {
		lines = append(lines, m.styles.warning.Render(
			" "+m.icon("triangle-alert")+" Original is missing"))
	} else {
		lines = append(lines, m.topLevelFieldRow(m.icon("file"), "Current file",
			formatBytes(group.Current.Bytes)+" · "+
				formatTimestamp(group.Current.Modified), width))
	}
	for _, copy := range group.Copies {
		availability := "remote index only"
		if copy.Available {
			availability = "available locally"
		}
		lines = append(lines, m.topLevelFieldRow(m.icon("copy"), sanitize(copy.Name),
			formatBytes(copy.Bytes)+" · "+availability, width))
	}
	lines = append(lines, "", m.styles.muted.Render(
		" Local actions: "+m.localConflictCapability()))
	return fillBlock(strings.Join(lines, "\n"), width, height)
}

func (m Model) localConflictCapability() string {
	if m.host.Restore {
		if m.host.Open {
			return "restore and open directory available"
		}
		return "restore available"
	}
	if m.host.Reason != "" {
		return m.host.Reason
	}
	return "verification pending"
}
