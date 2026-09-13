// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"strings"
)

func (m Model) tabsView(width int) string {
	labels := m.mainTabLabels()
	for index, label := range labels {
		if index == notificationsTab {
			if notices := m.notices(); len(notices) > 0 {
				base := m.tabLabel(" NOTIFICATIONS ", index == m.activeTab)
				labels[index] = base + m.noticeCountBadge(notices) + " "
				continue
			}
		}
		label = " " + label + " "
		labels[index] = m.tabLabel(label, index == m.activeTab)
	}
	return fitCell(strings.Join(labels, defaultStyles.separator.Render("│")), width)
}

func (m Model) tabLabel(label string, active bool) string {
	if active {
		return defaultStyles.activeTab.Render(label)
	}
	return defaultStyles.muted.Bold(true).Render(label)
}

func (m Model) mainTabLabels() []string {
	labels := []string{"OVERVIEW", "RESOLVE SYNC CONFLICTS", "NOTIFICATIONS"}
	if m.conflicts.loaded {
		labels[1] += fmt.Sprintf(" %d", len(m.conflicts.groups))
	} else if m.conflicts.loading {
		labels[1] += " " + m.loadingSpinner.View()
	}
	labels[1] += " beta"
	if notices := m.notices(); len(notices) > 0 {
		labels[2] += fmt.Sprintf(" (%d)", len(notices))
	}
	return labels
}

func (m Model) noticeCountBadge(notices []notice) string {
	value := fmt.Sprintf("(%d)", len(notices))
	severity := "success"
	for _, item := range notices {
		switch item.severity {
		case "danger":
			return defaultStyles.danger.Render(value)
		case "warning":
			severity = "warning"
		}
	}
	if severity == "warning" {
		return defaultStyles.warning.Bold(true).Render(value)
	}
	return defaultStyles.success.Render(value)
}
