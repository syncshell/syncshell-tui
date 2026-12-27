// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// footerHint is one key in the footer. When the line gets too long, the hints
// with the highest spare number go first; those without one always stay.
type footerHint struct {
	key   string
	label string
	spare int
}

// footerRows is the height of the footer: a task needs one row for its keys.
func footerRows(tabs bool) int {
	if tabs {
		return 2
	}
	return 1
}

func (m Model) footerView(width int) string {
	first := m.newsView(width)
	if m.task != nil {
		if first == "" {
			first = m.taskFooterView(width)
		}
		return first
	}
	if first == "" {
		first = renderFooterHints(m.styles, width, m.moveHints()...)
	}
	return first + "\n" + renderFooterHints(m.styles, width, m.otherHints()...)
}

// newsView is empty when there is nothing to say.
func (m Model) newsView(width int) string {
	// What happened since the last key comes first. A change that still runs or a
	// lost connection, which the header shows as well, must not hide it.
	var news []string
	if m.err != nil {
		news = append(news, m.styles.danger.Render(sanitize(m.err.Error())))
	}
	if m.feedback.text != "" {
		news = append(news, m.roleStyle(m.feedback.role).Render(sanitize(m.feedback.text)))
	}
	switch {
	case len(news) > 0:
		return fitCell(" "+strings.Join(news, " · "), width)
	case m.operation != "":
		return fitCell(" "+m.styles.accent.Render(
			m.loadingSpinner.View()+" "+sanitize(m.operation)), width)
	case m.linkErr != nil:
		return fitCell(" "+m.styles.danger.Render(sanitize(m.linkErr.Error())), width)
	}
	return ""
}

// moveHints are for getting around. The tabs show their
// numbers themselves, so that hint goes first. What opens something is the
// hardest to find out, so it stays.
func (m Model) moveHints() []footerHint {
	hints := []footerHint{{"1-3", "tabs", 5}}
	if m.activeTab == overviewTab {
		hints = append(hints, footerHint{"tab", "views", 3})
	}
	if m.hasDetails() {
		hints = append(hints, footerHint{"hjkl", "moves", 2})
	} else {
		hints = append(hints, footerHint{"j/k", "moves", 2}) // nothing to choose beside the list
	}
	hints = append(hints, footerHint{"enter", "details", 4})
	if opens := m.opensWhat(); opens != "" {
		hints = append(hints, footerHint{"o", opens, 0})
	}
	return hints
}

func (m Model) otherHints() []footerHint {
	hints := []footerHint{{"a", "actions", 0}}
	// Notifications have no filter: the letters would act as commands.
	if m.onFiles() {
		hints = append(hints, footerHint{"/", "search", 0})
	} else if m.activeTab != notificationsTab {
		hints = append(hints, footerHint{"/", "filter", 0})
	}
	if m.screenLayout(true).mode == layoutWide {
		hints = append(hints, footerHint{"ctrl+<-/->", "resize panes", 1})
	}
	return append(hints, footerHint{"?", "help", 0}, footerHint{"q", "quit", 0})
}

// opensWhat names what ctrl+enter and o open now.
func (m Model) opensWhat() string {
	if len(m.detailActions()) == 0 {
		return ""
	}
	if m.activeTab == conflictsTab {
		return "open file"
	}
	if m.focus == foldersFocus {
		return "open in files"
	}
	if row, ok := m.chosenFile(); ok && !row.entry.Dir {
		return "open file"
	}
	return "open directory"
}

func (m Model) taskFooterView(width int) string {
	hints := []footerHint{
		{"esc", "back", 0}, {"j/k", "select", 0}, {"enter", "choose", 0}, {"q", "quit", 1},
	}
	switch task := m.task.(type) {
	case *editorState:
		if task.saving {
			hints = []footerHint{{"esc/q", "wait", 0}}
		} else if task.discardConfirm {
			// The question takes the keys; the form's do nothing meanwhile.
			hints = []footerHint{{"y", "discard", 0}, {"n/esc", "keep editing", 0}}
		} else if task.form != nil {
			hints = append(task.form.footerHints(), footerHint{"q", "quit", 4})
		}
	case *confirmState:
		hints = []footerHint{{"y", "confirm", 0}, {"n/esc", "cancel", 0}, {"q", "quit", 1}}
	case *compareState:
		hints = []footerHint{
			{"n/N", "next / previous change", 0}, {"j/k", "scroll", 0}, {"h/l", "sideways", 2}, {"esc", "close", 0}, {"q", "quit", 1},
		}
	case *viewerState:
		hints = []footerHint{
			{"j/k", "scroll", 0}, {"r", "refresh", 0}, {"esc", "close", 0}, {"q", "quit", 1},
		}
	}
	return renderFooterHints(m.styles, width, hints...)
}

// renderFooterHints keeps the hints on one line. When it is too long, first
// the space after each key goes, then the gaps between the hints shrink, then
// spare hints are left out; the help lists them as well.
func renderFooterHints(styles styleSet, width int, hints ...footerHint) string {
	for {
		line := ""
		for _, space := range []struct{ key, hint string }{{" ", "   "}, {"", "   "}, {"", "  "}} {
			parts := make([]string, len(hints))
			for index, hint := range hints {
				label := space.key + hint.label
				if rest, found := strings.CutPrefix(hint.label, hint.key); found {
					label = rest // [q]uit
				}
				parts[index] = styles.accent.Render("["+hint.key+"]") + styles.text.Render(label)
			}
			line = " " + strings.Join(parts, space.hint)
			if ansi.StringWidth(line) <= width {
				return fitCell(line, width)
			}
		}
		spare := 0
		for index, hint := range hints {
			if hint.spare > hints[spare].spare {
				spare = index
			}
		}
		if len(hints) == 0 || hints[spare].spare == 0 {
			return fitCell(line, width)
		}
		hints = slices.Delete(slices.Clone(hints), spare, spare+1)
	}
}
