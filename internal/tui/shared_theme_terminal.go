// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// StopColorReports ends the reports of color changes that the TUI asks for.
// Without it the shell would get them after the TUI has ended.
const StopColorReports = ansi.ResetModeLightDark

// paletteSettleTime is for terminals that report a change before they have
// loaded their new colors.
const paletteSettleTime = 100 * time.Millisecond

type terminalColorsChangedMsg struct{}

// requestTerminalColors asks for the 16 colors, the text and the background,
// in this order: terminals answer in turn, so the background closes the set.
// A terminal that does not know a question stays silent.
func requestTerminalColors() tea.Cmd {
	var query strings.Builder
	query.WriteString(ansi.SetModeLightDark)
	for slot := range 16 {
		fmt.Fprintf(&query, "\x1b]4;%d;?\x07", slot)
	}
	query.WriteString("\x1b]10;?\x07\x1b]11;?\x07")
	return tea.Raw(query.String())
}

// updateTerminalColors takes the terminal's answers and its reports of a
// change; handled is false for every other message.
func (m Model) updateTerminalColors(message tea.Msg) (updated Model, command tea.Cmd, handled bool) {
	switch msg := message.(type) {
	case uv.UnknownOscEvent:
		slot, value, ok := paletteAnswer(string(msg))
		if !ok {
			return m, nil, false
		}
		m.terminal.ansi[slot] = ansi.XParseColor(value)
		m.unchanged = true // until the background closes the set
	case tea.ForegroundColorMsg:
		m.terminal.text = msg.Color
		m.unchanged = true
	case tea.BackgroundColorMsg:
		m.terminal.background = msg.Color
		m.restyle()
	case uv.DarkColorSchemeEvent, uv.LightColorSchemeEvent:
		m.unchanged = true
		return m, tea.Tick(paletteSettleTime, func(time.Time) tea.Msg {
			return terminalColorsChangedMsg{}
		}), true
	case terminalColorsChangedMsg, tea.FocusMsg:
		// Terminals without such reports are asked again when the user is back.
		m.unchanged = true
		return m, requestTerminalColors(), true
	case tea.ColorProfileMsg:
		m.outputProfile = msg.Profile
		m.restyle()
	default:
		return m, nil, false
	}
	return m, nil, true
}

// paletteAnswer reads "OSC 4 ; number ; color", ended by BEL or ST.
func paletteAnswer(sequence string) (slot int, value string, ok bool) {
	body, found := strings.CutPrefix(sequence, "\x1b]4;")
	if !found {
		return 0, "", false
	}
	number, value, found := strings.Cut(strings.TrimRight(body, "\x07\x1b\\"), ";")
	slot, err := strconv.Atoi(number)
	return slot, value, found && err == nil && slot >= 0 && slot < 16
}

// restyle derives all styles again from the theme and the terminal.
func (m *Model) restyle() {
	source := m.themes.source(m.terminal, m.outputProfile)
	m.styles = newStyleSet(source.palette(m.outputProfile))
	m.loadingSpinner.Style = m.styles.accent
	setInputStyle(&m.overviewFilter, m.styles.muted)
	setInputStyle(&m.conflicts.filter, m.styles.muted)
}
