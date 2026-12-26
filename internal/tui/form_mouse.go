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
	if f.editing && f.selected < len(fields) {
		// Otherwise a checkbox would be "edited", which takes all keys.
		fields[f.selected].input.Blur()
		fields[f.selected].area.Blur()
		f.editing = false
	}
	f.selected = index
	return f.activate(fields[index])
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
