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
	news := m.newsView(width)
	if m.task != nil {
		if news == "" {
			news = m.taskFooterView(width)
		}
		return news
	}
	rows := m.footerGrid(width)
	if news != "" {
		rows[0] = news
	}
	return rows[0] + "\n" + rows[1]
}

// footerColumn has the hints of both rows that start at the same place. The
// last ones of a row may be wider than what is above or below them.
type footerColumn struct{ top, bottom []footerHint }

func (m Model) footerGrid(width int) [2]string {
	columns := m.footerColumns()
	for {
		for _, gap := range []int{3, 2} {
			if rows, fits := m.drawColumns(columns, gap, width); fits {
				return rows
			}
		}
		// The hint with the highest spare number goes; the help lists it as well.
		var worst *[]footerHint
		at, spare := 0, 0
		for index := range columns {
			for _, side := range []*[]footerHint{&columns[index].top, &columns[index].bottom} {
				for position, hint := range *side {
					if hint.spare > spare {
						worst, at, spare = side, position, hint.spare
					}
				}
			}
		}
		if worst == nil {
			rows, _ := m.drawColumns(columns, 2, width)
			return rows
		}
		*worst = slices.Delete(slices.Clone(*worst), at, at+1)
		columns = closeGaps(columns)
	}
}

// closeGaps puts the hints of a row next to each other after one is gone.
func closeGaps(columns []footerColumn) []footerColumn {
	var rows [2][]footerHint
	for _, column := range columns {
		rows[0], rows[1] = append(rows[0], column.top...), append(rows[1], column.bottom...)
	}
	closed := make([]footerColumn, max(len(rows[0]), len(rows[1])))
	for index := range closed {
		if index < len(rows[0]) {
			closed[index].top = rows[0][index : index+1]
		}
		if index < len(rows[1]) {
			closed[index].bottom = rows[1][index : index+1]
		}
	}
	return closed
}

func (m Model) drawColumns(columns []footerColumn, gap, width int) (rows [2]string, fits bool) {
	fits = true
	for index, column := range columns {
		var cells [2]string
		for row, hints := range [2][]footerHint{column.top, column.bottom} {
			for at, hint := range hints {
				if at > 0 {
					cells[row] += strings.Repeat(" ", gap)
				}
				cells[row] += drawHint(m.styles, hint, " ")
			}
		}
		wide := max(ansi.StringWidth(cells[0]), ansi.StringWidth(cells[1]))
		for row := range rows {
			if index > 0 {
				rows[row] += strings.Repeat(" ", gap)
			}
			rows[row] += cells[row] + strings.Repeat(" ", wide-ansi.StringWidth(cells[row]))
		}
	}
	for row := range rows {
		rows[row] = strings.TrimRight(rows[row], " ")
		fits = fits && ansi.StringWidth(rows[row])+1 <= width
		rows[row] = fitCell(" "+rows[row], width)
	}
	return rows, fits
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

// footerColumns puts what moves around above what does something. The tabs show
// their numbers themselves, so that hint goes first. What opens something is the
// hardest to find out, so it stays.
func (m Model) footerColumns() []footerColumn {
	one := func(key, label string, spare int) []footerHint { return []footerHint{{key, label, spare}} }
	tabs, details := one("1-3", "tabs", 5), one("enter", "details", 4)
	if action, ok := m.otherView(); ok && action.kind == actionOpenTree {
		details = one("enter", "files", 4)
	}
	actions, help, quit := one("a", "actions", 0), one("?", "help", 0), one("q", "quit", 0)
	moves := one("hjkl", "moves", 2)
	if !m.hasDetails() {
		moves = one("j/k", "moves", 2) // nothing to choose beside the list
	}
	var opens, find, resize []footerHint
	if what := m.opensWhat(); what != "" {
		opens = one("o", what, 0)
	}
	// Notifications have no filter: the letters would act as commands.
	if m.onFiles() {
		find = one("/", "search", 0)
	} else if m.activeTab != notificationsTab {
		find = one("/", "filter", 0)
	}
	wide := m.screenLayout(true).mode == layoutWide
	if wide {
		resize = one("ctrl+<-/->", "resize panes", 1)
	}
	switch {
	case m.activeTab == overviewTab && wide:
		return []footerColumn{{tabs, actions}, {one("tab", "views", 3), find}, {append(moves, details...), resize}, {opens, append(help, quit...)}}
	case m.activeTab == overviewTab:
		return []footerColumn{{tabs, actions}, {one("tab", "views", 3), find}, {moves, help}, {details, quit}, {opens, nil}}
	case m.activeTab == conflictsTab && wide:
		return []footerColumn{{tabs, actions}, {moves, find}, {details, resize}, {opens, append(help, quit...)}}
	case m.activeTab == conflictsTab:
		return []footerColumn{{tabs, actions}, {moves, find}, {details, help}, {opens, quit}}
	case wide:
		return []footerColumn{{tabs, actions}, {append(moves, details...), resize}, {nil, append(help, quit...)}}
	}
	return []footerColumn{{tabs, actions}, {moves, help}, {details, quit}}
}

// opensWhat names what ctrl+enter and o open now.
func (m Model) opensWhat() string {
	if len(m.detailActions()) == 0 {
		return ""
	}
	if m.activeTab == conflictsTab {
		return "open file"
	}
	if row, ok := m.chosenFile(); m.focus == filesFocus && ok && !row.entry.Dir {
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

func drawHint(styles styleSet, hint footerHint, space string) string {
	label := space + hint.label
	if rest, found := strings.CutPrefix(hint.label, hint.key); found {
		label = rest // [q]uit
	}
	return styles.accent.Render("["+hint.key+"]") + styles.text.Render(label)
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
				parts[index] = drawHint(styles, hint, space.key)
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
