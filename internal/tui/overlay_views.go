// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import "strings"

func (m Model) helpView() string {
	return strings.Join([]string{
		defaultStyles.accent.Render("Keyboard help"),
		"  1 / 2 / 3     select workspace",
		"  Tab / S-Tab   next / previous workspace",
		"  h / l         move through horizontal choices",
		"  j / k         move through vertical choices",
		"  Enter         open details or choose",
		"  Esc           return one level",
		"  /             filter the current list",
		"  p             pause or resume selection",
		"  s             scan selected folder",
		"  r             refresh",
		"  a             selected item actions",
		"  Ctrl-P        global commands",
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
	if m.editor.form == nil {
		lines = append(lines, "No editable form is available.", "",
			dimStyle.Render("Esc close"))
		return strings.Join(lines, "\n")
	}
	lines = append(lines, m.editor.form.view(max(24, m.width-2), max(5, m.height-9)))
	lines = append(lines, "", "Secret values shown as "+secretPlaceholder+
		" remain unchanged.")
	if len(m.editor.hints) > 0 {
		lines = append(lines, "Hints: "+strings.Join(m.editor.hints, " | "))
	}
	return strings.Join(lines, "\n")
}
