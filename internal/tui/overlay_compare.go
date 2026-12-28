// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/localfiles"
	"github.com/syncshell/syncshell-tui/internal/textdiff"
)

// compareLimit is the size up to which a file is read for a comparison.
const compareLimit = 2 << 20

// compareState shows the current file and one of its conflict copies.
type compareState struct {
	name        string
	left, right string // what the two sides are
	rows        []textdiff.Row
	changes     []int // the first row of each change
	note        string
	err         error
	loading     bool
	requestID   int64
	top, column int
}

type compareMsg struct {
	generation int64
	requestID  int64
	rows       []textdiff.Row
	note       string
	err        error
}

func (*compareState) view(m Model) string { return m.compareView() }
func (*compareState) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	return m.updateCompareKey(key)
}

func (m Model) compare() *compareState { t, _ := m.task.(*compareState); return t }

func (m Model) openCompare(copyPath string) (Model, tea.Cmd) {
	selected, _ := m.selectedConflict()
	group, index, ok := m.conflictCopy(selected.ID, copyPath)
	if !ok || group.Current == nil {
		return m, nil
	}
	other := group.Copies[index]
	describe := func(name string, file conflictdomain.File) string {
		return name + "  " + formatBytes(file.Bytes) + "  " + fileTime(file.Modified)
	}
	state := &compareState{
		name: group.Current.Name, left: describe("Current file", *group.Current), right: describe("Copy", other),
		loading: true, requestID: m.nextRequestID(),
	}
	m.beginViewContext()
	m.task = state
	ctx, client, home, generation, id := m.currentViewContext(), m.client, m.snapshot.System.Tilde, m.generation, state.requestID
	return m, func() tea.Msg {
		rows, note, err := compareFiles(ctx, client, group.Root, home, group.Path, other.Path)
		return compareMsg{generation, id, rows, note, err}
	}
}

func compareFiles(ctx context.Context, client Client, root, home, left, right string) ([]textdiff.Row, string, error) {
	limited, cancel := context.WithTimeout(ctx, hostVerifyTimeout)
	defer cancel()
	if err := localfiles.CanRead(limited, client); err != nil {
		return nil, "", err
	}
	return compareTexts(root, home, left, right)
}

func compareTexts(root, home, left, right string) ([]textdiff.Row, string, error) {
	const openBoth = "Open both in their program to compare them."
	var texts [2]string
	for index, name := range []string{left, right} {
		content, err := localfiles.Read(root, home, name, compareLimit)
		if errors.Is(err, localfiles.ErrTooLarge) {
			return nil, "Files above " + formatBytes(compareLimit) + " are not compared here.\n" + openBoth, nil
		} else if err != nil {
			return nil, "", err
		}
		texts[index] = string(content)
	}
	if texts[0] == texts[1] {
		return nil, "Both have the same content.", nil
	}
	if !textdiff.IsText([]byte(texts[0])) || !textdiff.IsText([]byte(texts[1])) {
		return nil, "These are not text files.\n" + openBoth, nil
	}
	rows, note := textdiff.Compare(texts[0], texts[1]), ""
	if textdiff.Endings(texts[0], texts[1]) {
		note = "The lines also end differently."
	}
	return rows, note, nil
}

// markNoText looks at the start of the versions of each conflict, so that only
// texts offer a comparison. What cannot be read stays as it is.
func markNoText(ctx context.Context, client Client, home string, groups []conflictdomain.Group) {
	limited, cancel := context.WithTimeout(ctx, hostVerifyTimeout)
	defer cancel()
	if len(groups) > 0 && localfiles.CanRead(limited, client) == nil {
		lookForNoText(groups, home)
	}
}

// lookForNoText is markNoText for files that may be read.
func lookForNoText(groups []conflictdomain.Group, home string) {
	look := func(root string, file *conflictdomain.File) {
		if !file.Available {
			return
		}
		start, err := localfiles.ReadStart(root, home, file.Path, 8192)
		file.NoText = file.Bytes > compareLimit || err == nil && !textdiff.StartsAsText(start)
	}
	for _, group := range groups {
		if group.Current == nil {
			continue // nothing to compare with
		}
		look(group.Root, group.Current)
		for index := range group.Copies {
			look(group.Root, &group.Copies[index])
		}
	}
}

func (m Model) updateCompare(msg compareMsg) (Model, tea.Cmd) {
	state := m.compare()
	if state == nil || msg.generation != m.generation || msg.requestID != state.requestID {
		return m, nil
	}
	m.closeViewContext()
	state.loading, state.rows, state.note, state.err = false, msg.rows, msg.note, msg.err
	for index, row := range msg.rows {
		if row.Kind != textdiff.Same && (index == 0 || msg.rows[index-1].Kind == textdiff.Same) {
			state.changes = append(state.changes, index)
		}
	}
	if len(state.changes) > 0 {
		m.showRow(state.changes[0])
	}
	return m, nil
}

// showRow puts a row near the top, with a little of what is before it.
func (m Model) showRow(row int) { m.compare().top = m.compareTop(row - 2) }

func (m Model) compareTop(top int) int {
	return max(0, min(top, len(m.compare().rows)-m.compareHeight()))
}

// compareHeight is the rows left below the title, the sides and a rule, and
// above the count of the changes.
func (m Model) compareHeight() int { return max(1, m.screenLayout(false).bodyHeight-5) }

func (m Model) updateCompareKey(message tea.KeyPressMsg) (Model, tea.Cmd) {
	state, page := m.compare(), max(1, m.compareHeight()-1)
	switch message.String() {
	case "esc":
		m.closeOverlay()
		return m, nil
	case "down", "j":
		state.top++
	case "up", "k":
		state.top--
	case "pgdown", "space":
		state.top += page
	case "pgup":
		state.top -= page
	case "home", "g":
		state.top = 0
	case "end", "G":
		state.top = len(state.rows)
	case "right", "l":
		state.column += 8
	case "left", "h":
		state.column = max(0, state.column-8)
	case "n":
		for _, change := range state.changes {
			if m.compareTop(change-2) > state.top {
				m.showRow(change)
				return m, nil
			}
		}
	case "N", "p":
		for index := len(state.changes) - 1; index >= 0; index-- {
			if top := m.compareTop(state.changes[index] - 2); top < state.top {
				state.top = top
				return m, nil
			}
		}
	}
	state.top = m.compareTop(state.top)
	return m, nil
}

func (m Model) compareView() string {
	state, width := m.compare(), m.width
	lines := []string{" " + m.styles.strong(m.styles.warning).Render(truncate(sanitize(state.name), width-2))}
	switch {
	case state.loading:
		return strings.Join(append(lines, "", " "+m.loadingSpinner.View()+" Reading both versions"), "\n")
	case state.err != nil:
		return strings.Join(append(lines, "", " "+m.styles.danger.Render(truncate(sanitize(state.err.Error()), width-2))), "\n")
	case len(state.rows) == 0:
		lines = append(lines, " "+m.styles.muted.Render(state.left), " "+m.styles.muted.Render(state.right), "")
		for line := range strings.SplitSeq(state.note, "\n") {
			lines = append(lines, " "+m.styles.text.Render(line))
		}
		return strings.Join(lines, "\n")
	}
	side := (width - 3) / 2
	digits := len(fmt.Sprint(len(state.rows)))
	cell := func(number int, text string, style lipgloss.Style) string {
		if number == 0 {
			return strings.Repeat(" ", side)
		}
		text = sanitize(strings.ReplaceAll(text, "\t", "    "))
		text = ansi.TruncateLeft(text, state.column, "")
		return m.styles.muted.Render(fmt.Sprintf(" %*d ", digits, number)) + style.Render(fitCell(truncate(text, side-digits-2), side-digits-2))
	}
	lines = append(lines, m.styles.info.Render(fitCell(" "+truncate(state.left, side-1), side))+"   "+
		m.styles.info.Render(truncate(state.right, side)), divider(m.styles, width))
	height := m.compareHeight()
	for _, row := range state.rows[state.top:min(len(state.rows), state.top+height)] {
		style, sign := m.styles.muted, " "
		if row.Kind != textdiff.Same {
			// The signs are those of sdiff, for whoever sees no colors.
			style, sign = m.styles.text, map[textdiff.Kind]string{textdiff.Changed: "|", textdiff.LeftOnly: "<", textdiff.RightOnly: ">"}[row.Kind]
		}
		lines = append(lines, cell(row.LeftNumber, row.Left, style)+" "+m.styles.strong(m.styles.warning).Render(sign)+" "+
			cell(row.RightNumber, row.Right, style))
	}
	for len(lines) < height+3 {
		lines = append(lines, "")
	}
	summary := countNoun(len(state.changes), "change")
	if len(state.changes) == 0 {
		summary = "No line differs"
	}
	last := min(len(state.rows), state.top+height)
	summary += fmt.Sprintf(" · lines %d to %d of %d", state.top+1, last, len(state.rows))
	return strings.Join(append(lines, "", " "+m.styles.muted.Render(cmp.Or(strings.TrimSpace(summary+"  "+state.note), summary))), "\n")
}
