// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// drawnScreen is the last rendered view; it is current until a message changes
// something. Bubble Tea need not call View after every message.
type drawnScreen struct {
	view    tea.View
	current bool
	headed  bool   // the view starts with the header
	below   string // what is under the header, or empty once that has changed
}

// View renders the current terminal state.
func (m Model) View() tea.View {
	if m.unchanged && m.screen.current {
		return m.screen.view
	}
	content := ""
	if m.headerOnly && m.screen.below != "" {
		content = strings.TrimSuffix(m.styles.render(m.headerView(m.width)), "\x1b[m") + m.screen.below
	} else {
		hasTabs := m.task == nil
		m.screen.headed = false
		content = m.styles.render(m.renderScreen(m.screenLayout(hasTabs), hasTabs))
	}
	below := ""
	if parts := strings.SplitAfterN(content, "\n", m.bannerShift()+2); m.screen.headed && len(parts) == m.bannerShift()+2 {
		below = "\n" + parts[len(parts)-1]
	}
	view := tea.NewView(content)
	view.AltScreen = true
	view.WindowTitle = "Syncshell"
	view.ReportFocus = true // to ask for the terminal's colors again
	view.MouseMode = tea.MouseModeCellMotion
	*m.screen = drawnScreen{view: view, current: true, headed: m.screen.headed, below: below}
	return view
}

func (m Model) renderScreen(layout screenLayout, hasTabs bool) string {
	if layout.mode == layoutTooSmall {
		return m.tooSmallView(layout)
	}
	if m.first != nil {
		return m.firstStartView(layout)
	}
	loading := m.updatedAt.IsZero() && m.link != linkOnline
	if loading && m.linkErr != nil {
		return m.initialErrorView(layout)
	}
	body := ""
	switch {
	case m.task != nil:
		body = m.task.view(m)
	case loading:
		body = m.loadingView(layout)
	default:
		body = m.workspaceBody(layout)
	}
	body = fillBlock(body, layout.width, layout.bodyHeight)
	if m.task == nil {
		body = m.drawIntro(body, layout.width)
	}
	m.screen.headed = true
	rows := []string{m.headerView(layout.width), divider(m.styles, layout.width)}
	if hasTabs {
		rows = append(rows, m.tabsView(layout.width), divider(m.styles, layout.width))
	}
	rows = append(rows,
		body,
		divider(m.styles, layout.width),
		m.footerView(layout.width),
	)
	return strings.Join(rows, "\n")
}

// masterDetail shows a list beside its details, or only the focused of the two
// where both do not fit.
func (m Model) masterDetail(layout screenLayout, master, detail string, rule int) string {
	if layout.mode == layoutWide {
		return joinPanes(m.styles, master, detail, layout, rule)
	}
	if m.region == focusDetail {
		return detail
	}
	return master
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

// startLogo spells SYNCSHELL; its rows have one width, so centering keeps the
// letters aligned.
var startLogo = []string{
	"█▀▀ █ █ █▄ █ ▄▀▀ █▀▀ █ █ █▀▀ █   █  ",
	"▀▀█  █  █ ▀█ █   ▀▀█ █▀█ █▀  █   █  ",
	"▀▀▀  ▀  ▀  ▀  ▀▀ ▀▀▀ ▀ ▀ ▀▀▀ ▀▀▀ ▀▀▀",
}

func (m Model) logoLines(layout screenLayout) []string {
	logo := startLogo
	if layout.width < 72 || layout.height < 20 {
		logo = []string{"SYNCSHELL"}
	}
	lines := make([]string, 0, len(logo))
	for _, line := range logo {
		lines = append(lines, m.styles.accent.Render(centerCell(line, layout.width)))
	}
	return lines
}

// loadingView keeps to the lower edge, below the logo.
func (m Model) loadingView(layout screenLayout) string {
	return strings.Repeat("\n", max(0, layout.bodyHeight-3)) +
		centerCell(m.loadingSpinner.View()+" Loading folders and devices", layout.width) + "\n" +
		m.styles.muted.Render(centerCell(sanitize(m.client.Endpoint()), layout.width))
}

// retryingText says that the TUI keeps trying without the user.
var retryingText = fmt.Sprintf("Retrying every %d seconds", int(retryInterval/time.Second))

func (m Model) initialErrorView(layout screenLayout) string {
	lines := []string{
		m.styles.danger.Render(centerCell("SYNCSHELL", layout.width)),
		"",
		m.styles.danger.Render(centerCell("Connection failed", layout.width)),
		centerCell(sanitize(m.linkErr.Error()), layout.width),
		m.styles.info.Render(centerCell(retryingText, layout.width)),
		"",
		m.styles.muted.Render(centerCell("r retry now   c connection details   q quit", layout.width)),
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
