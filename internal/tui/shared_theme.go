// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"image/color"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
)

// palette holds the color of each role. A nil color is the terminal's own.
type palette struct {
	background   color.Color // set only if the TUI paints it
	text         color.Color
	muted        color.Color
	separator    color.Color
	accent       color.Color
	onAccent     color.Color
	info         color.Color
	success      color.Color
	warning      color.Color
	danger       color.Color
	magenta      color.Color
	selected     color.Color
	selectedText color.Color
	// basic says that these are the terminal's own colors by number. Many
	// terminals turn them into their bright ones when the text is bold.
	basic bool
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
	marker    lipgloss.Style // points at the selected row
	alert     lipgloss.Style
	painted   string // starts the painted text and background colors
	basic     bool
}

func newStyleSet(colors palette) styleSet {
	styles := styleSet{basic: colors.basic, screen: lipgloss.NewStyle()}
	if colors.background != nil {
		styles.screen = styles.screen.Foreground(colors.text).Background(colors.background)
		styles.painted = strings.SplitN(styles.screen.Render(" "), " ", 2)[0]
	}
	plain := func(role color.Color) lipgloss.Style {
		if role == nil {
			return lipgloss.NewStyle()
		}
		return lipgloss.NewStyle().Foreground(role)
	}
	filled := func(role, surface color.Color) lipgloss.Style {
		if surface == nil {
			return lipgloss.NewStyle().Reverse(true).Bold(true)
		}
		return plain(role).Background(surface).Bold(true)
	}
	styles.text = plain(colors.text)
	// Without a color secondary text stays plain: how faint a terminal shows
	// faint text is not known. Lines may be faint.
	styles.muted = plain(colors.muted)
	styles.separator = plain(colors.separator).Faint(colors.separator == nil)
	styles.accent = styles.strong(plain(colors.accent))
	styles.info = plain(colors.info)
	styles.success = styles.strong(plain(colors.success))
	styles.warning = plain(colors.warning)
	styles.danger = styles.strong(plain(colors.danger))
	styles.magenta = plain(colors.magenta)
	accent := colors.accent
	if colors.onAccent == nil {
		accent = nil // no color is known to be readable on it
	}
	styles.activeTab = filled(colors.onAccent, accent)
	styles.alert = styles.warning.Reverse(true).Bold(true)
	styles.selected = filled(colors.selectedText, colors.selected)
	styles.marker = styles.selected
	if colors.selected != nil && colors.success != nil && contrast(colors.success, colors.selected) >= 2 {
		styles.marker = filled(colors.success, colors.selected)
	}
	return styles
}

// strong makes a style bold where that keeps its color.
func (s styleSet) strong(style lipgloss.Style) lipgloss.Style {
	return style.Bold(!s.basic)
}

func (s styleSet) render(content string) string {
	content = s.screen.Render(content)
	if s.painted == "" {
		return content
	}
	// Nested styles reset the outer colors before the terminal sees them.
	for _, reset := range []string{"\x1b[0m", "\x1b[m", "\x1b[39m", "\x1b[49m"} {
		content = strings.ReplaceAll(content, reset, reset+s.painted)
	}
	return content + "\x1b[m"
}

// newInput, setInputStyle and newArea drop the components' own colors, which are made for a
// dark background: on a white terminal the line being typed was black on
// black. Plain text follows the terminal or the painted screen by itself.
func newInput(placeholder lipgloss.Style) textinput.Model {
	input := textinput.New()
	input.Prompt = ""
	setInputStyle(&input, placeholder)
	return input
}

func setInputStyle(input *textinput.Model, placeholder lipgloss.Style) {
	styles := input.Styles()
	plain := textinput.StyleState{Placeholder: placeholder}
	styles.Focused, styles.Blurred, styles.Cursor.Color = plain, plain, lipgloss.NoColor{}
	input.SetStyles(styles)
}

func newArea() textarea.Model {
	area := textarea.New()
	area.Prompt = ""
	area.ShowLineNumbers = true
	faint := lipgloss.NewStyle().Faint(true)
	styles := area.Styles()
	plain := textarea.StyleState{
		LineNumber: faint, Placeholder: faint, Selection: lipgloss.NewStyle().Reverse(true),
	}
	styles.Focused, styles.Blurred, styles.Cursor.Color = plain, plain, lipgloss.NoColor{}
	area.SetStyles(styles)
	return area
}

// qrStyle is black on white whatever the theme is: many apps read nothing else.
// The white is drawn, so that it also works where there are no colors.
var qrStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffffff")).Background(lipgloss.Color("#000000"))
