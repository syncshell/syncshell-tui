// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/colorprofile"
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
	return fitCell(strings.Join(labels, m.styles.separator.Render("│")), width)
}

func (m Model) tabLabel(label string, active bool) string {
	if active {
		// Without colors every tab is just bold; reverse video keeps the
		// active one visible.
		if m.outputProfile == colorprofile.ASCII || m.outputProfile == colorprofile.NoTTY {
			return m.styles.activeTab.Reverse(true).Render(label)
		}
		return m.styles.activeTab.Render(label)
	}
	return m.styles.muted.Bold(true).Render(label)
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
	warning := false
	for _, item := range notices {
		switch item.severity {
		case severityDanger:
			return m.styles.danger.Render(value)
		case severityWarning:
			warning = true
		}
	}
	if warning {
		return m.styles.warning.Bold(true).Render(value)
	}
	return m.styles.success.Render(value)
}

func (m Model) headerView(width int) string {
	instance := sanitize(m.client.Endpoint())
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID == m.snapshot.System.MyID && device.Name != "" {
			instance = sanitize(device.Name)
			break
		}
	}
	left := m.styles.accent.Render("HOME") +
		m.styles.separator.Render(" / ") +
		m.styles.text.Bold(true).Render(instance)
	marker := m.icons.glyph("status-small")
	state := m.styles.muted.Bold(true).Render(marker + " CONNECTING")
	switch {
	case m.link == linkShutdown:
		state = m.styles.warning.Bold(true).Render(marker + " SHUTDOWN")
	case m.link == linkReconnect:
		state = m.styles.warning.Bold(true).Render(marker + " RECONNECT")
	case m.link == linkOnline:
		state = m.styles.success.Render(marker + " CONNECTED")
	case !m.updatedAt.IsZero():
		state = m.styles.warning.Bold(true).Render(marker + " STALE")
	case m.linkErr != nil:
		state = m.styles.danger.Render(marker + " OFFLINE")
	}
	if !m.updatedAt.IsZero() {
		state += m.styles.info.Render("  updated " + relativeTime(m.updatedAt))
	}
	return edgeCell(" "+left, state+" ", width)
}
