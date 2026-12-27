// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m Model) tabsView(width int) string {
	labels := m.mainTabLabels()
	for index, label := range labels {
		badge := ""
		if notices := m.notices(); index == notificationsTab && len(notices) > 0 {
			label = strings.TrimSuffix(label, noticeCount(notices))
			badge = m.noticeCountBadge(notices) + " "
		} else {
			label += " "
		}
		labels[index] = m.tabLabel(" "+label, index == m.activeTab) + badge
	}
	return fitCell(strings.Join(labels, m.styles.separator.Render("│")), width)
}

func (m Model) tabLabel(label string, active bool) string {
	if active {
		return m.styles.activeTab.Render(label)
	}
	return m.styles.strong(m.styles.muted).Render(label)
}

// mainTabLabels are the tabs with the keys that open them, or without where the
// window is too narrow for both.
func (m Model) mainTabLabels() []string {
	labels := []string{"OVERVIEW", "RESOLVE SYNC CONFLICTS", "NOTIFICATIONS"}
	if m.conflicts.loaded {
		labels[1] += fmt.Sprintf(" %d", len(m.conflicts.groups))
	} else if m.conflicts.loading {
		labels[1] += " " + m.loadingSpinner.View()
	}
	labels[1] += " (beta)"
	if notices := m.notices(); len(notices) > 0 {
		labels[2] += " " + noticeCount(notices)
	}
	numbered := make([]string, len(labels))
	width := 0
	for index, label := range labels {
		numbered[index] = fmt.Sprintf("[%d] %s", index+1, label)
		width += ansi.StringWidth(" " + numbered[index] + " │")
	}
	if width-1 > m.width {
		return labels
	}
	return numbered
}

func noticeCount(notices []notice) string { return fmt.Sprintf("(%d)", len(notices)) }

func (m Model) noticeCountBadge(notices []notice) string {
	value := noticeCount(notices)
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
		return m.styles.strong(m.styles.warning).Render(value)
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
	state := m.styles.strong(m.styles.muted).Render(marker + " CONNECTING")
	switch {
	case m.link == linkShutdown:
		state = m.styles.strong(m.styles.warning).Render(marker + " SHUTDOWN")
	case m.link == linkReconnect:
		state = m.styles.strong(m.styles.warning).Render(marker + " RECONNECT")
	case m.link == linkOnline:
		state = m.styles.success.Render(marker + " CONNECTED")
	case !m.updatedAt.IsZero():
		state = m.styles.strong(m.styles.warning).Render(marker + " STALE")
	case m.linkErr != nil:
		state = m.styles.danger.Render(marker + " OFFLINE")
	}
	if badge := m.pausedBadge(); badge != "" {
		state = badge + "  " + state
	}
	if !m.updatedAt.IsZero() {
		updated := m.styles.info.Render("  updated " + relativeTime(m.updatedAt))
		if ansi.StringWidth(left+state+updated)+3 <= width {
			state += updated
		}
	}
	return edgeCell(" "+left, state+" ", width)
}

// pausedBadge shows on every tab that something is paused, and stands out when
// nothing syncs at all: a pause outlives the TUI, and p is easily hit.
func (m Model) pausedBadge() string {
	folders, devices := m.paused()
	remotes := 0
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID != m.snapshot.System.MyID {
			remotes++
		}
	}
	icon := m.icons.glyph("pause") + " "
	switch {
	case folders > 0 && folders == len(m.snapshot.Config.Folders):
		return m.styles.alert.Render(" " + icon + "ALL FOLDERS PAUSED ")
	case devices > 0 && devices == remotes:
		return m.styles.alert.Render(" " + icon + "ALL DEVICES PAUSED ")
	}
	var parts []string
	if folders > 0 {
		parts = append(parts, countNoun(folders, "folder"))
	}
	if devices > 0 {
		parts = append(parts, countNoun(devices, "device"))
	}
	if len(parts) == 0 {
		return ""
	}
	return m.styles.warning.Render(icon + strings.ToUpper(strings.Join(parts, ", ")) + " PAUSED")
}
