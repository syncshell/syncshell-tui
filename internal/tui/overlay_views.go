// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import "strings"

func (m Model) helpView() string {
	return strings.Join([]string{
		selectedStyle.Render("Keyboard help"),
		"  1 / 2 / 3     select main tab",
		"  Tab           switch folder/device focus",
		"  j / k         move selection",
		"  p             pause or resume selection",
		"  s             scan selected folder",
		"  r             refresh",
		"  a             selected item actions",
		"  g             global actions",
		"  ? / Esc       close help",
		"  q / Ctrl-C    quit",
	}, "\n")
}

func (m Model) menuView() string {
	lines := []string{selectedStyle.Render(sanitize(m.menu.title)), ""}
	visible := max(3, m.height-14)
	start := max(0, m.menu.index-visible/2)
	end := min(len(m.menu.entries), start+visible)
	start = max(0, end-visible)
	if start > 0 {
		lines = append(lines, dimStyle.Render("  ..."))
	}
	for index, entry := range m.menu.entries[start:end] {
		index += start
		marker := "  "
		line := entry.label
		if index == m.menu.index {
			marker = "> "
			line = selectedStyle.Render(line)
		}
		lines = append(lines, marker+line)
	}
	if end < len(m.menu.entries) {
		lines = append(lines, dimStyle.Render("  ..."))
	}
	lines = append(lines, "", dimStyle.Render("Enter choose  Esc close"))
	return strings.Join(lines, "\n")
}

func (m Model) confirmView() string {
	lines := []string{
		warningStyle.Render(sanitize(m.confirm.title)),
		"",
	}
	for _, line := range strings.Split(m.confirm.detail, "\n") {
		lines = append(lines, sanitize(line))
	}
	lines = append(lines, "", "Press y to confirm or n to cancel.")
	if m.confirm.busy {
		lines[len(lines)-1] = "Applying operation..."
	}
	return strings.Join(lines, "\n")
}

func (m Model) editorView() string {
	lines := []string{selectedStyle.Render(sanitize(m.editor.title)), ""}
	if m.editor.loading {
		return strings.Join(append(lines, "Loading configuration..."), "\n")
	}
	if m.editor.err != nil {
		lines = append(lines, errorStyle.Render(sanitize(m.editor.err.Error())), "")
	}
	if m.editor.discardConfirm {
		lines = append(lines,
			warningStyle.Render("Discard unsaved changes?"),
			"Press y to discard or n to continue editing.")
		return strings.Join(lines, "\n")
	}
	lines = append(lines, m.editor.area.View(), "")
	status := "Ctrl-S save  Esc close"
	if m.editor.saving {
		status = "Saving configuration..."
	}
	lines = append(lines, dimStyle.Render(status),
		"Secret values shown as "+secretPlaceholder+" remain unchanged.")
	if len(m.editor.hints) > 0 {
		lines = append(lines, "Hints: "+strings.Join(m.editor.hints, " | "))
	}
	return strings.Join(lines, "\n")
}

func (m Model) footer() string {
	status := m.helpBubble.View(footerKeys(m.activeTab, m.width < 100))
	if m.operation != "" {
		status += "\n" + accentStyle.Render(m.operation+" in progress")
	} else if m.err != nil {
		status += "\n" + errorStyle.Render(sanitize(m.err.Error()))
	} else if m.feedback != "" {
		status += "\n" + accentStyle.Render(sanitize(m.feedback))
	}
	return status
}
