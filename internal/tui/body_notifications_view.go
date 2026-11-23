// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"strings"
	"time"
)

func (m Model) notificationWorkspaceView(layout screenLayout) string {
	master := m.notificationMasterView(layout.masterWidth, layout.bodyHeight)
	detail := m.notificationDetailView(layout.detailWidth, layout.bodyHeight)
	if layout.mode == layoutWide {
		return joinPanes(m.styles, master, detail, layout)
	}
	if m.region == focusDetail {
		return fillBlock(detail, layout.width, layout.bodyHeight)
	}
	return fillBlock(master, layout.width, layout.bodyHeight)
}

func (m Model) notificationMasterView(width, height int) string {
	notices := m.notices()
	lines := []string{edgeCell(" Notifications",
		fmt.Sprintf("%d active ", len(notices)), width)}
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
	visible, _ := visibleSlice(notices, selected, max(1, height-1))
	for _, item := range visible {
		iconName := noticeIconName(item.severity)
		icon := m.noticeIcon(item.severity)
		line := edgeCell("   "+icon+" "+sanitize(item.title),
			strings.ToUpper(string(item.severity))+" ", width)
		if item.id == m.noticeID {
			line = edgeCell("   "+m.icons.glyph(iconName)+" "+sanitize(item.title),
				strings.ToUpper(string(item.severity))+" ", width)
			line = m.styles.selected.Render(fitCell(
				" "+m.icons.glyph("selected")+" "+strings.TrimLeft(line, " "), width))
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (m Model) notificationDetailView(width, height int) string {
	lines := []string{" " + m.styles.accent.Render("Notification details")}
	selected, ok := m.selectedNotice()
	if !ok {
		lines = append(lines, m.styles.muted.Render(" Select a notification"))
		return fillBlock(strings.Join(lines, "\n"), width, height)
	}
	lines = append(lines,
		" "+m.noticeIcon(selected.severity)+" "+
			m.styles.accent.Render(sanitize(selected.title)),
		"",
		" "+sanitize(selected.detail),
	)
	if selected.id == "errors" {
		for _, item := range m.snapshot.Errors {
			lines = append(lines, m.topLevelFieldRow(m.icon("clock"),
				item.When.Local().Format(time.RFC3339), sanitize(item.Message), width))
		}
	}
	if len(selected.actions) > 0 {
		lines = append(lines, "", m.styles.muted.Render(
			" Actions: "+strings.Join(actionLabels(selected.actions), " · ")))
	}
	return fillBlock(strings.Join(lines, "\n"), width, height)
}

func actionLabels(entries []actionEntry) []string {
	labels := make([]string, len(entries))
	for index, entry := range entries {
		labels[index] = entry.label
	}
	return labels
}

func (m Model) noticeIcon(level severity) string {
	return m.icon(noticeIconName(level))
}

func noticeIconName(level severity) string {
	switch level {
	case severityDanger:
		return "circle-alert"
	case severityWarning:
		return "triangle-alert"
	default:
		return "dot"
	}
}
