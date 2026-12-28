// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func (m Model) notificationWorkspaceView(layout screenLayout) string {
	return m.masterDetail(layout,
		m.notificationMasterView(layout.masterWidth, layout.masterHeight),
		m.overviewDetailView(layout.detailWidth), overviewHeadRows-1)
}

func (m Model) notificationMasterView(width, height int) string {
	notices := m.notices()
	lines := []string{fitCell(" "+m.singleView("Notifications", len(notices), width), width), divider(m.styles, width)}
	if len(notices) == 0 {
		return strings.Join(append(lines,
			m.styles.muted.Render(" No actionable notifications")), "\n")
	}
	selected := 0
	for index, item := range notices {
		if item.id == m.noticeID {
			selected = index
		}
	}
	visible, _ := visibleSlice(notices, selected, max(1, height-overviewHeadRows))
	for _, item := range visible {
		line := edgeCell("   "+m.noticeIcon(item.severity)+" "+sanitize(item.title),
			strings.ToUpper(string(item.severity))+" ", width)
		if item.id == m.noticeID {
			line = m.selectedRow(line, width)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// singleView is the head of a tab that has only one view.
func (m Model) singleView(name string, count, width int) string {
	selected := 0
	if m.region == focusDetail {
		selected = -1
	}
	view := segmented(m.styles, "View: ", []string{name}, []string{fmt.Sprint(count)}, selected)
	if ansi.StringWidth(view)+2 > width {
		return segmented(m.styles, "", []string{name}, nil, selected)
	}
	return view
}

func (m Model) notificationDetailView(width int) string {
	selected, ok := m.selectedNotice()
	if !ok {
		return m.styles.muted.Render(" Select a notification")
	}
	lines := []string{" " + m.noticeIcon(selected.severity) + " " + m.styles.strong(m.styles.warning).Render(sanitize(selected.title))}
	for index, action := range selected.actions {
		style := m.styles.accent
		if m.region == focusDetail && m.detailSection == index {
			style = m.styles.selected
		}
		lines = append(lines, style.Render(" "+m.icons.glyph("fold-closed")+" "+action.label))
	}
	lines = append(lines, "")
	for _, line := range wrappedLines(sanitize(selected.detail), max(1, width-2)) {
		lines = append(lines, " "+line)
	}
	if selected.id == "errors" {
		for _, item := range m.snapshot.Errors {
			lines = append(lines, "", " "+m.icon("clock")+" "+
				m.styles.info.Render(item.When.Local().Format(time.RFC3339)))
			for _, line := range wrappedLines(sanitize(item.Message), max(1, width-4)) {
				lines = append(lines, "   "+line)
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) noticeIcon(level severity) string {
	switch level {
	case severityDanger:
		return m.icon("circle-alert")
	case severityWarning:
		return m.icon("triangle-alert")
	default:
		return m.icon("dot")
	}
}
