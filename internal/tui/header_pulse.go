// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// A light runs through the logo while something is transferred, and the logo
// rests while nothing is. It moves one column at a time, so that a frame costs
// a few letters, also over SSH. The desktop app takes as long for a lap.
const (
	pulseLap   = 6200 * time.Millisecond
	pulseWidth = 5 // columns of the light
)

type pulseMsg struct{ id int64 }

// transfers tells whether the rates in the header are above zero.
func (m Model) transfers() bool {
	return m.link == linkOnline && m.ratesKnown && m.rates.Download+m.rates.Upload > 0
}

// startPulse starts a lap, unless one runs: that one goes on by itself.
func (m Model) startPulse() (Model, tea.Cmd) {
	if m.still || m.pulse > 0 || !m.transfers() {
		return m, nil
	}
	m.pulse, m.pulseID = 1, m.nextRequestID()
	return m, m.pulseCmd()
}

func pulseSteps() int { return ansi.StringWidth(bannerLogo[0]) + pulseWidth }

func (m Model) pulseCmd() tea.Cmd {
	id := m.pulseID
	return tea.Tick(pulseLap/time.Duration(pulseSteps()), func(time.Time) tea.Msg { return pulseMsg{id} })
}

// updatePulse always ends the lap, so that the light never stops halfway.
func (m Model) updatePulse(msg pulseMsg) (Model, tea.Cmd) {
	if msg.id != m.pulseID || m.pulse == 0 {
		m.unchanged = true
		return m, nil
	}
	m.headerOnly = true
	if m.pulse++; m.pulse <= pulseSteps() {
		return m, m.pulseCmd()
	}
	m.pulse = 0
	return m.startPulse()
}

// logoText draws a row of the logo with the light where it is now. A short logo
// has the same lap.
func (m Model) logoText(row string) string {
	if m.pulse == 0 {
		return m.styles.accent.Render(row)
	}
	cells := []rune(row)
	head := m.pulse * (len(cells) + pulseWidth) / pulseSteps()
	from, to := max(0, min(len(cells), head-pulseWidth)), min(len(cells), head)
	var text strings.Builder
	for _, part := range []struct {
		cells []rune
		style lipgloss.Style
	}{{cells[:from], m.styles.accent}, {cells[from:to], m.styles.strong(m.styles.text)}, {cells[to:], m.styles.accent}} {
		if len(part.cells) > 0 {
			text.WriteString(part.style.Render(string(part.cells)))
		}
	}
	return text.String()
}
