// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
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

func divider(width int) string {
	return defaultStyles.separator.Render(strings.Repeat("─", max(1, width)))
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

func joinPanes(left, right string, layout screenLayout) string {
	leftLines := strings.Split(fillBlock(left, layout.masterWidth, layout.bodyHeight), "\n")
	rightLines := strings.Split(fillBlock(right, layout.detailWidth, layout.bodyHeight), "\n")
	separator := defaultStyles.separator.Render("│")
	lines := make([]string, layout.bodyHeight)
	for index := range lines {
		lines[index] = leftLines[index] + separator + rightLines[index]
	}
	return strings.Join(lines, "\n")
}

func segmented(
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
				value = defaultStyles.accent.Render(value)
			} else {
				value = defaultStyles.text.Bold(true).Render(value)
			}
			parts[index] = defaultStyles.warning.Render("[") + value +
				defaultStyles.warning.Render("]")
		} else {
			parts[index] = defaultStyles.muted.Bold(true).Render(option)
		}
		if index < len(counts) && counts[index] != "" {
			parts[index] += " " + defaultStyles.info.Bold(true).Render(
				"("+counts[index]+")",
			)
		}
	}
	return defaultStyles.accent.Render(label+": ") + strings.Join(parts, " ")
}
