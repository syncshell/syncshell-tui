// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type footerHint struct {
	key   string
	label string
}

func (m Model) footerView(width int) string {
	if m.operation != "" {
		return fitCell(" "+defaultStyles.accent.Render(
			m.loadingSpinner.View()+" "+sanitize(m.operation)), width)
	}
	if m.err != nil {
		return fitCell(" "+defaultStyles.danger.Render(sanitize(m.err.Error())), width)
	}
	if m.feedback != "" {
		return fitCell(" "+defaultStyles.success.Render(sanitize(m.feedback)), width)
	}
	if m.hasTaskSurface() {
		return m.taskFooterView(width)
	}
	if m.activeTab == overviewTab {
		if width < 100 {
			return renderFooterHints(width,
				footerHint{"tab", "tabs"},
				footerHint{"h/l", "view"},
				footerHint{"j/k", "select"},
				footerHint{"/", "filter"},
				footerHint{"a", "actions"},
				footerHint{"?", "help"},
				footerHint{"q", "quit"},
			)
		}
		return renderFooterHints(width,
			footerHint{"tab/S-tab", "tabs"},
			footerHint{"h/l", "folders/devices"},
			footerHint{"j/k", "select"},
			footerHint{"/", "filter"},
			footerHint{"enter", "details"},
			footerHint{"a", "actions"},
			footerHint{"?", "help"},
			footerHint{"q", "quit"},
		)
	}
	return renderFooterHints(width,
		footerHint{"tab/S-tab", "workspaces"},
		footerHint{"j/k", "select"},
		footerHint{"/", "filter"},
		footerHint{"enter", "details"},
		footerHint{"a", "actions"},
		footerHint{"?", "help"},
		footerHint{"q", "quit"},
	)
}

func (m Model) taskFooterView(width int) string {
	hints := []footerHint{
		{"esc", "back"}, {"j/k", "select"}, {"enter", "choose"}, {"q", "quit"},
	}
	switch m.surface {
	case surfaceEditor:
		if m.editor != nil && m.editor.saving {
			hints = []footerHint{{"esc", "wait"}, {"q", "quit"}}
		} else if m.editor != nil && m.editor.form != nil {
			hints = m.editor.form.footerHints()
			hints = append(hints, footerHint{"q", "quit"})
		}
	case surfaceConfirm:
		hints = []footerHint{{"y", "confirm"}, {"n/esc", "cancel"}, {"q", "quit"}}
	case surfaceViewer:
		hints = []footerHint{
			{"j/k", "scroll"}, {"r", "refresh"}, {"esc", "close"}, {"q", "quit"},
		}
	case surfaceSupport:
		hints = []footerHint{{"enter", "save"}, {"esc", "close"}, {"q", "quit"}}
	}
	return renderFooterHints(width, hints...)
}

func renderFooterHints(width int, hints ...footerHint) string {
	const gap = "   "
	rows := make([][]string, 0, 2)
	current := make([]string, 0, len(hints))
	for _, hint := range hints {
		key := defaultStyles.accent.Render("[" + hint.key + "]")
		label := defaultStyles.text.Render(hint.label)
		part := key + " " + label
		candidate := append(append([]string(nil), current...), part)
		if len(current) > 0 && footerRowWidth(candidate, gap) > width {
			rows = append(rows, current)
			current = []string{part}
			continue
		}
		current = candidate
	}
	if len(current) > 0 {
		rows = append(rows, current)
	}
	if len(rows) > 1 && len(rows[len(rows)-1]) == 1 {
		previous := rows[len(rows)-2]
		last := rows[len(rows)-1]
		balanced := append([]string{previous[len(previous)-1]}, last...)
		if footerRowWidth(balanced, gap) <= width {
			rows[len(rows)-2] = previous[:len(previous)-1]
			rows[len(rows)-1] = balanced
		}
	}
	lines := make([]string, len(rows))
	for index, row := range rows {
		lines[index] = fitCell(" "+strings.Join(row, gap), width)
	}
	return strings.Join(lines, "\n")
}

func footerRowWidth(parts []string, gap string) int {
	return ansi.StringWidth(" " + strings.Join(parts, gap))
}
