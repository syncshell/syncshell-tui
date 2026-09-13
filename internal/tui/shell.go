// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// View renders the current terminal state.
func (m Model) View() tea.View {
	hasTabs := !m.hasTaskSurface()
	layout := m.screenLayout(hasTabs)
	content := m.renderScreen(layout, hasTabs)
	content = defaultStyles.screen.Render(content)
	view := tea.NewView(content)
	view.AltScreen = true
	view.WindowTitle = "Syncshell"
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

func (m Model) renderScreen(layout screenLayout, hasTabs bool) string {
	if layout.mode == layoutTooSmall {
		return m.tooSmallView(layout)
	}
	if m.updatedAt.IsZero() && !m.online {
		if m.err != nil && !m.loading {
			return m.initialErrorView(layout)
		}
		return m.loadingView(layout)
	}
	body := m.workspaceBody(layout)
	if m.hasTaskSurface() {
		body = m.taskSurfaceView()
	}
	rows := []string{m.headerView(layout.width), divider(layout.width)}
	if hasTabs {
		rows = append(rows, m.tabsView(layout.width), divider(layout.width))
	}
	rows = append(rows,
		fillBlock(body, layout.width, layout.bodyHeight),
		divider(layout.width),
		m.footerView(layout.width),
	)
	return strings.Join(rows, "\n")
}

func (m Model) workspaceBody(layout screenLayout) string {
	switch m.activeTab {
	case conflictsTab:
		return m.conflictWorkspaceView(layout)
	case notificationsTab:
		return m.notificationWorkspaceView(layout)
	default:
		return m.overviewView(layout)
	}
}

func (m Model) hasTaskSurface() bool {
	return m.surface != surfaceNone
}

func (m Model) taskSurfaceView() string {
	switch m.surface {
	case surfaceEditor:
		return m.editorView()
	case surfaceItems:
		return m.itemsView()
	case surfaceVersions:
		return m.versionsView()
	case surfaceViewer:
		return m.viewerView()
	case surfaceSupport:
		return m.supportView()
	case surfaceIgnored:
		return m.ignoredView()
	case surfaceConfirm:
		return m.confirmView()
	case surfaceMenu:
		return m.menuView()
	case surfaceHelp:
		return m.helpView()
	default:
		return ""
	}
}

func (m Model) loadingView(layout screenLayout) string {
	logo := []string{
		"█▀▀ █ █ █▄ █ ▄▀▀ █ █ █▀▀ █   █",
		"▀▀█  █  █ ▀█ █   █▀█ █▀  █   █",
		"▀▀▀  ▀  ▀  ▀  ▀▀ ▀ ▀ ▀▀▀ ▀▀▀ ▀▀▀",
	}
	if layout.width < 72 || layout.height < 20 {
		logo = []string{"SYNCSHELL"}
	}
	lines := make([]string, 0, len(logo)+4)
	for _, line := range logo {
		lines = append(lines, defaultStyles.accent.Render(centerCell(line, layout.width)))
	}
	lines = append(lines, "",
		centerCell(m.loadingSpinner.View()+" Loading folders and devices", layout.width),
		defaultStyles.muted.Render(centerCell(sanitize(m.client.Endpoint()), layout.width)),
	)
	return centeredBlock(lines, layout.width, layout.height)
}

func (m Model) initialErrorView(layout screenLayout) string {
	lines := []string{
		defaultStyles.danger.Render(centerCell("SYNCSHELL", layout.width)),
		"",
		defaultStyles.danger.Render(centerCell("Connection failed", layout.width)),
		centerCell(sanitize(m.err.Error()), layout.width),
		"",
		defaultStyles.muted.Render(centerCell("r retry   c connection details   q quit", layout.width)),
	}
	if m.connectionDetails {
		lines = append(lines, "",
			centerCell("Endpoint: "+sanitize(m.client.Endpoint()), layout.width))
		if path := sanitize(m.client.ConfigPath()); path != "" {
			lines = append(lines, centerCell("Config: "+path, layout.width))
		}
	}
	return centeredBlock(lines, layout.width, layout.height)
}

func (m Model) tooSmallView(layout screenLayout) string {
	message := []string{
		"Terminal too small",
		"Need 60x16",
	}
	return centeredBlock(message, layout.width, layout.height)
}

func centeredBlock(lines []string, width, height int) string {
	top := max(0, (height-len(lines))/2)
	content := make([]string, 0, height)
	for range top {
		content = append(content, "")
	}
	for _, line := range lines {
		content = append(content, centerCell(line, width))
	}
	return fillBlock(strings.Join(content, "\n"), width, height)
}

func (m Model) headerView(width int) string {
	instance := sanitize(m.client.Endpoint())
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID == m.snapshot.System.MyID && device.Name != "" {
			instance = sanitize(device.Name)
			break
		}
	}
	left := defaultStyles.accent.Render("HOME") +
		defaultStyles.separator.Render(" / ") +
		defaultStyles.text.Bold(true).Render(instance)
	marker := m.icons.glyph("status-small")
	state := defaultStyles.muted.Bold(true).Render(marker + " CONNECTING")
	switch {
	case m.shutdownComplete:
		state = defaultStyles.warning.Bold(true).Render(marker + " SHUTDOWN")
	case m.reconnectRequired:
		state = defaultStyles.warning.Bold(true).Render(marker + " RECONNECT")
	case m.online:
		state = defaultStyles.success.Render(marker + " CONNECTED")
	case m.stale:
		state = defaultStyles.warning.Bold(true).Render(marker + " STALE")
	case m.err != nil:
		state = defaultStyles.danger.Render(marker + " OFFLINE")
	}
	if !m.updatedAt.IsZero() {
		state += defaultStyles.info.Render("  updated " + relativeTime(m.updatedAt))
	}
	return edgeCell(" "+left, state+" ", width)
}
