// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"image/color"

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
	screen    lipgloss.Style
	text      lipgloss.Style
	muted     lipgloss.Style
	separator lipgloss.Style
	accent    lipgloss.Style
	info      lipgloss.Style
	success   lipgloss.Style
	warning   lipgloss.Style
	danger    lipgloss.Style
	magenta   lipgloss.Style
	activeTab lipgloss.Style
	selected  lipgloss.Style
}

func newStyleSet(colors palette) styleSet {
	screen := lipgloss.NewStyle()
	if colors.background != nil {
		screen = screen.Background(colors.background)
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
		selected: lipgloss.NewStyle().
			Foreground(colors.selectedText).
			Background(colors.selected).
			Bold(true),
	}
}

var nativePalette = palette{
	text:         lipgloss.Color("15"),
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

var defaultStyles = newStyleSet(nativePalette)

var (
	dimStyle      = defaultStyles.muted
	errorStyle    = defaultStyles.danger
	warningStyle  = defaultStyles.warning
	selectedStyle = defaultStyles.selected
)

func applyPalette(colors palette) {
	defaultStyles = newStyleSet(colors)
	dimStyle = defaultStyles.muted
	errorStyle = defaultStyles.danger
	warningStyle = defaultStyles.warning
	selectedStyle = defaultStyles.selected
}
