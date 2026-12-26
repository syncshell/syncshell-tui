// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"cmp"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

type palette struct {
	background   color.Color
	text         color.Color
	muted        color.Color
	separator    color.Color
	accent       color.Color
	info         color.Color
	success      color.Color
	warning      color.Color
	danger       color.Color
	magenta      color.Color
	selected     color.Color
	selectedText color.Color
}

type styleSet struct {
	screen     lipgloss.Style
	text       lipgloss.Style
	muted      lipgloss.Style
	separator  lipgloss.Style
	accent     lipgloss.Style
	info       lipgloss.Style
	success    lipgloss.Style
	warning    lipgloss.Style
	danger     lipgloss.Style
	magenta    lipgloss.Style
	activeTab  lipgloss.Style
	primaryKey lipgloss.Style
	selected   lipgloss.Style
	background string
}

func newStyleSet(colors palette, paintBackground bool) styleSet {
	screen := lipgloss.NewStyle()
	background := ""
	if paintBackground && colors.background != nil {
		screen = screen.Background(colors.background)
		background = strings.SplitN(screen.Render(" "), " ", 2)[0]
	}
	return styleSet{
		screen:    screen,
		text:      lipgloss.NewStyle().Foreground(colors.text),
		muted:     lipgloss.NewStyle().Foreground(colors.muted),
		separator: lipgloss.NewStyle().Foreground(colors.separator),
		accent:    lipgloss.NewStyle().Foreground(colors.accent).Bold(true),
		info:      lipgloss.NewStyle().Foreground(colors.info),
		success:   lipgloss.NewStyle().Foreground(colors.success).Bold(true),
		warning:   lipgloss.NewStyle().Foreground(colors.warning),
		danger:    lipgloss.NewStyle().Foreground(colors.danger).Bold(true),
		magenta:   lipgloss.NewStyle().Foreground(colors.magenta),
		activeTab: lipgloss.NewStyle().
			Foreground(colors.selectedText).
			Background(colors.accent).
			Bold(true),
		// Dark text on the accent, readable on light accents too.
		primaryKey: lipgloss.NewStyle().
			Foreground(cmp.Or[color.Color](colors.background, lipgloss.Color("0"))).
			Background(colors.accent).
			Bold(true),
		selected: lipgloss.NewStyle().
			Foreground(colors.selectedText).
			Background(colors.selected).
			Bold(true),
		background: background,
	}
}

func (s styleSet) render(content string) string {
	content = s.screen.Render(content)
	if s.background == "" {
		return content
	}
	// Nested styles reset the outer background before the terminal sees it.
	for _, reset := range []string{"\x1b[0m", "\x1b[m", "\x1b[49m"} {
		content = strings.ReplaceAll(content, reset, reset+s.background)
	}
	return content + "\x1b[m"
}

func nativePalette() palette {
	return palette{
		text:         lipgloss.NoColor{}, // the terminal's own, also on white
		muted:        lipgloss.Color("8"),
		separator:    lipgloss.Color("8"),
		accent:       lipgloss.Color("6"),
		info:         lipgloss.Color("6"),
		success:      lipgloss.Color("10"),
		warning:      lipgloss.Color("11"),
		danger:       lipgloss.Color("9"),
		magenta:      lipgloss.Color("13"),
		selected:     lipgloss.Color("4"),
		selectedText: lipgloss.Color("15"),
	}
}
