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
		return fitCell(" "+m.styles.accent.Render(
			m.loadingSpinner.View()+" "+sanitize(m.operation)), width)
	}
	for _, err := range []error{m.err, m.linkErr} {
		if err != nil {
			return fitCell(" "+m.styles.danger.Render(sanitize(err.Error())), width)
		}
	}
	if m.feedback.text != "" {
		return fitCell(" "+m.roleStyle(m.feedback.role).Render(sanitize(m.feedback.text)), width)
	}
	if m.task != nil {
		return m.taskFooterView(width)
	}
	if m.activeTab == overviewTab {
		if width < 100 {
			return renderFooterHints(m.styles, width,
				footerHint{"tab", "tabs"},
				footerHint{"h/l", "view"},
				footerHint{"j/k", "select"},
				footerHint{"/", "filter"},
				footerHint{"a", "actions"},
				footerHint{"?", "help"},
				footerHint{"q", "quit"},
			)
		}
		return renderFooterHints(m.styles, width,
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
	hints := []footerHint{{"tab/S-tab", "workspaces"}, {"j/k", "select"}}
	// Only the conflicts tab has a filter; on notifications the letters would
	// act as commands.
	if m.activeTab == conflictsTab {
		hints = append(hints, footerHint{"/", "filter"})
	}
	hints = append(hints, footerHint{"enter", "details"}, footerHint{"a", "actions"},
		footerHint{"?", "help"}, footerHint{"q", "quit"})
	return renderFooterHints(m.styles, width, hints...)
}

func (m Model) taskFooterView(width int) string {
	hints := []footerHint{
		{"esc", "back"}, {"j/k", "select"}, {"enter", "choose"}, {"q", "quit"},
	}
	switch task := m.task.(type) {
	case *editorState:
		if task.saving {
			// No key works while a save runs; leaving would cut it off halfway.
			return fitCell(" "+m.styles.muted.Render("Saving: wait for the result"), width)
		} else if task.discardConfirm {
			// The question takes the keys; the form's do nothing meanwhile.
			hints = []footerHint{{"y", "discard"}, {"n/esc", "keep editing"}}
		} else if task.form != nil {
			hints = append(task.form.footerHints(), footerHint{"q", "quit"})
		}
	case *confirmState:
		hints = []footerHint{{"y", "confirm"}, {"n/esc", "cancel"}, {"q", "quit"}}
	case *viewerState:
		hints = []footerHint{
			{"j/k", "scroll"}, {"r", "refresh"}, {"esc", "close"}, {"q", "quit"},
		}
	}
	return renderFooterHints(m.styles, width, hints...)
}

func renderFooterHints(styles styleSet, width int, hints ...footerHint) string {
	const gap = "   "
	rows := make([][]string, 0, 2)
	current := make([]string, 0, len(hints))
	for _, hint := range hints {
		key := styles.accent.Render("[" + hint.key + "]")
		label := styles.text.Render(hint.label)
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
