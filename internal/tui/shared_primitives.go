// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func fitCell(value string, width int) string {
	if width <= 0 {
		return ""
	}
	value = ansi.Truncate(value, width, "")
	return value + strings.Repeat(" ", max(0, width-ansi.StringWidth(value)))
}

func centerCell(value string, width int) string {
	if width <= 0 {
		return ""
	}
	value = ansi.Truncate(value, width, "")
	left := max(0, (width-ansi.StringWidth(value))/2)
	return fitCell(strings.Repeat(" ", left)+value, width)
}

func edgeCell(left, right string, width int) string {
	if width <= 0 {
		return ""
	}
	right = ansi.Truncate(right, width, "")
	remaining := max(0, width-ansi.StringWidth(right)-1)
	left = ansi.Truncate(left, remaining, "")
	gap := max(1, width-ansi.StringWidth(left)-ansi.StringWidth(right))
	return ansi.Truncate(left+strings.Repeat(" ", gap)+right, width, "")
}

func divider(styles styleSet, width int) string {
	return styles.separator.Render(strings.Repeat("─", max(1, width)))
}

func fillBlock(content string, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	lines := strings.Split(content, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	for index := range lines {
		lines[index] = fitCell(lines[index], width)
	}
	return strings.Join(lines, "\n")
}

func joinPanes(styles styleSet, left, right string, layout screenLayout) string {
	leftLines := strings.Split(fillBlock(left, layout.masterWidth, layout.bodyHeight), "\n")
	rightLines := strings.Split(fillBlock(right, layout.detailWidth, layout.bodyHeight), "\n")
	separator := styles.separator.Render("│")
	lines := make([]string, layout.bodyHeight)
	for index := range lines {
		lines[index] = leftLines[index] + separator + rightLines[index]
	}
	return strings.Join(lines, "\n")
}

// selectedRow marks a list row; the colors in it would not be readable on the
// selection.
func (m Model) selectedRow(row string, width int) string {
	return m.styles.selected.Render(fitCell(
		" "+m.icons.glyph("selected")+" "+strings.TrimLeft(ansi.Strip(row), " "), width))
}

func segmented(
	styles styleSet,
	label string,
	options, counts []string,
	selected int,
	focused bool,
) string {
	parts := make([]string, len(options))
	for index, option := range options {
		if index == selected {
			value := option
			if focused {
				value = styles.accent.Render(value)
			} else {
				value = styles.text.Bold(true).Render(value)
			}
			parts[index] = styles.warning.Render("[") + value +
				styles.warning.Render("]")
		} else {
			parts[index] = styles.strong(styles.muted).Render(option)
		}
		if index < len(counts) && counts[index] != "" {
			parts[index] += " " + styles.strong(styles.info).Render(
				"("+counts[index]+")",
			)
		}
	}
	return styles.accent.Render(label+": ") + strings.Join(parts, " ")
}

// moveSelected returns the identity delta rows from selected, wrapping around.
// A selection no longer listed moves relative to the first row; an empty list
// selects nothing.
func moveSelected[T any](items []T, selected string, delta int, identity func(T) string) string {
	if len(items) == 0 {
		return ""
	}
	index := max(0, slices.IndexFunc(items, func(item T) bool {
		return identity(item) == selected
	}))
	return identity(items[wrapIndex(index+delta, len(items))])
}

func wrapIndex(index, length int) int {
	if length == 0 {
		return 0
	}
	index %= length
	if index < 0 {
		index += length
	}
	return index
}
