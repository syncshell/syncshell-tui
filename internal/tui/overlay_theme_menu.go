// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

func (m Model) openThemeMenu() Model {
	if m.themes == nil {
		return m
	}
	choices := m.themes.Choices()
	entries := make([]actionEntry, 0, len(choices))
	selected := m.themes.Selection()
	index := 0
	for choiceIndex, choice := range choices {
		label := choice.Label
		if choice.ID == selected {
			label = "* " + label
			index = choiceIndex
		}
		entries = append(entries, actionEntry{
			label: label, kind: actionSelectTheme, target: choice.ID,
		})
	}
	m.task = &actionMenu{title: "TUI theme", entries: entries, index: index}
	return m
}

func (m Model) selectTUITheme(theme string) (Model, tea.Cmd) {
	if m.themes == nil {
		return m, nil
	}
	definition, err := m.themes.selectTheme(theme)
	if err != nil {
		m.err = err
		return m, nil
	}
	m.applyTheme(definition)
	if !m.colorLocked && m.preferredColor > colorprofile.ASCII {
		profile := m.preferredColor
		return m, func() tea.Msg {
			return tea.ColorProfileMsg{Profile: profile}
		}
	}
	return m, nil
}

func (m *Model) applyTheme(theme resolvedTheme) {
	m.styles = newStyleSet(theme.palette, theme.paintBackground)
	m.loadingSpinner.Style = m.styles.accent
}
