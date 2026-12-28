// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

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
	left = ansi.Truncate(left, remaining, "…")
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

// joinPanes puts two panes side by side. rule is the row with a horizontal line
// in both, or -1.
func joinPanes(styles styleSet, left, right string, layout screenLayout, rule int) string {
	leftLines := strings.Split(fillBlock(left, layout.masterWidth, layout.bodyHeight), "\n")
	rightLines := strings.Split(fillBlock(right, layout.detailWidth, layout.bodyHeight), "\n")
	separator := styles.separator.Render("│")
	lines := make([]string, layout.bodyHeight)
	for index := range lines {
		lines[index] = leftLines[index] + separator + rightLines[index]
		if index == rule {
			lines[index] = leftLines[index] + styles.separator.Render("┼") + rightLines[index]
		}
	}
	return strings.Join(lines, "\n")
}

// selectedRow marks a list row; the colors in it would not be readable on the
// selection.
func (m Model) selectedRow(row string, width int) string {
	return m.styles.marker.Render(" "+m.icons.glyph("selected")+" ") +
		m.styles.selected.Render(fitCell(strings.TrimLeft(ansi.Strip(row), " "), width-3))
}

// viewGap keeps the views apart, now that each has a number.
const viewGap = "   "

func segmented(styles styleSet, label string, options, counts []string, selected int) string {
	return segmentedWith(styles, viewsRow{label, counts, viewGap}, options, selected)
}

func segmentedWith(styles styleSet, row viewsRow, options []string, selected int) string {
	parts := make([]string, len(options))
	for index, option := range options {
		parts[index] = bracketed(styles, option, index == selected)
		if index < len(row.counts) && row.counts[index] != "" {
			parts[index] += " " + styles.strong(styles.info).Render("("+row.counts[index]+")")
		}
	}
	label := row.label
	if name, _, found := strings.Cut(label, ":"); found {
		label = styles.accent.Underline(true).Render(name) + styles.accent.Render(": ")
	}
	return label + strings.Join(parts, row.gap)
}

// bracketed marks the option that has the keys.
func bracketed(styles styleSet, option string, selected bool) string {
	if !selected {
		return styles.strong(styles.muted).Render(option)
	}
	return styles.warning.Render("[") + styles.text.Bold(true).Render(option) + styles.warning.Render("]")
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
