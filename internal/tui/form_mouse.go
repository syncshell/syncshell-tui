// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (f *formState) click(x, y int) tea.Cmd {
	if y == 0 {
		if tab, ok := f.tabAt(x); ok {
			f.tab = tab
			f.selected = 0
			f.editing = false
		}
		return nil
	}
	if y < 2 {
		return nil
	}
	fields := f.activeFields()
	index := y - 2
	if index < 0 || index >= len(fields) {
		return nil
	}
	f.selected = index
	field := fields[index]
	switch field.spec.kind {
	case fieldBoolean, fieldIgnored, fieldMembership, fieldFolderMembership:
		field.boolValue = !field.boolValue
		field.changed = true
	case fieldSelect:
		f.editing = true
	default:
		f.editing = true
		if field.spec.kind == fieldMultiline {
			return field.area.Focus()
		}
		return field.input.Focus()
	}
	return nil
}

func (f *formState) tabAt(x int) (int, bool) {
	column := 0
	indices := f.visibleTabIndices()
	for position, index := range indices {
		width := ansi.StringWidth(" " + f.tabs[index].name + " ")
		if len(f.tabs) > 5 && (position == 0 || position == len(indices)-1) {
			width++
		}
		if x >= column && x < column+width {
			return index, true
		}
		column += width + 1
	}
	return 0, false
}
