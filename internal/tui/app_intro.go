// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The logo assembles itself over the main screen after the start, a light runs
// through it, and it falls apart again. It holds nothing up: everything loads
// and works behind it, and the first key or click ends it.
const (
	introDrawn  = 1800 * time.Millisecond
	introShown  = 3 * time.Second
	introGone   = 6 * time.Second
	introFrame  = time.Second / 30
	introSparks = 0.12 // of a phase that one cell takes to change
)

// introState is nil once the logo is gone.
type introState struct {
	started time.Time
	elapsed time.Duration
}

type introMsg struct{}

func (m Model) updateIntro() (Model, tea.Cmd) {
	if m.intro == nil {
		m.unchanged = true
		return m, nil
	}
	next := *m.intro
	if next.started.IsZero() {
		next.started = time.Now()
	}
	next.elapsed = time.Since(next.started)
	if next.elapsed >= introGone {
		m.intro = nil
		return m, nil
	}
	m.intro = &next
	return m, tea.Tick(introFrame, func(time.Time) tea.Msg { return introMsg{} })
}

// introLogo is the largest logo that fits, with an empty border.
func (m Model) introLogo(width, height int) []string {
	logo := startLogo
	switch {
	case width >= 80 && height >= 11:
		logo = doubledLogo()
	case m.icons.profile == IconASCII || width < 44:
		logo = []string{"S Y N C S H E L L"}
	}
	border := strings.Repeat(" ", ansi.StringWidth(logo[0])+4)
	framed := []string{border}
	for _, row := range logo {
		framed = append(framed, "  "+row+"  ")
	}
	return append(framed, border)
}

// doubledLogo draws every half block of the logo as a full one, two cells wide.
func doubledLogo() []string {
	var rows []string
	for _, row := range startLogo {
		upper := strings.NewReplacer("▀", "██", "▄", "  ", "█", "██", " ", "  ").Replace(row)
		lower := strings.NewReplacer("▀", "  ", "▄", "██", "█", "██", " ", "  ").Replace(row)
		rows = append(rows, upper, lower)
	}
	return rows[:len(rows)-1] // the last lower half is empty
}

// drawIntro puts the logo as it is now over the middle of body.
func (m Model) drawIntro(body string, width int) string {
	if m.intro == nil {
		return body
	}
	lines := strings.Split(body, "\n")
	logo := m.introLogo(width, len(lines))
	left := (width - ansi.StringWidth(logo[0])) / 2
	top := (len(lines) - len(logo)) / 2
	if left < 0 || top < 0 {
		return body
	}
	for y, row := range logo {
		lines[top+y] = m.introRow(lines[top+y], []rune(row), y, left)
	}
	return strings.Join(lines, "\n")
}

// introRow joins runs of equally drawn cells: of the logo, or of what is
// behind where the logo is not there yet or no more.
func (m Model) introRow(behind string, row []rune, y, left int) string {
	var out, run strings.Builder
	out.WriteString(ansi.Cut(behind, 0, left) + "\x1b[m")
	kind, start := introBehind, 0
	flush := func(end int) {
		if kind == introBehind {
			out.WriteString(ansi.Cut(behind, left+start, left+end) + "\x1b[m")
		} else {
			out.WriteString(m.introStyle(kind).Render(run.String()))
		}
		run.Reset()
		start = end
	}
	for x, cell := range row {
		next, glyph := m.introCell(cell, x, y, len(row))
		if next != kind {
			flush(x)
			kind = next
		}
		run.WriteRune(glyph)
	}
	flush(len(row))
	out.WriteString(ansi.Cut(behind, left+len(row), ansi.StringWidth(behind)))
	return out.String()
}

type introKind uint8

const (
	introBehind introKind = iota
	introSolid
	introLight
	introSpark
)

func (m Model) introStyle(kind introKind) lipgloss.Style {
	switch kind {
	case introLight:
		return m.styles.strong(m.styles.text)
	case introSpark:
		return m.styles.info
	}
	return m.styles.accent
}

// introCell tells how one cell looks now. The wave runs from left to right;
// scatter lets the cells of a letter arrive and leave one by one.
func (m Model) introCell(cell rune, x, y, width int) (introKind, rune) {
	scatter := float64((x*7919+y*104729+x*y*31)%97) / 97
	at := (float64(x)/float64(width)*0.7 + scatter*0.3) * (1 - introSparks)
	now := m.intro.elapsed
	leaving := now >= introShown
	phase := float64(now) / float64(introDrawn)
	if leaving {
		phase = float64(now-introShown) / float64(introGone-introShown)
	}
	change := (phase - at) / introSparks
	if leaving {
		change = 1 - change
	}
	switch {
	case change <= 0:
		return introBehind, cell
	case change < 1:
		if cell == ' ' && scatter > 0.4 {
			return introSolid, ' '
		}
		sparks := []rune("░▒▓")
		if m.icons.profile == IconASCII {
			sparks = []rune(".:+")
		}
		return introSpark, sparks[int(change*3)]
	}
	if cell == '█' && m.icons.profile == IconASCII {
		cell = '#'
	}
	light := float64(now-introDrawn) / float64(introShown-introDrawn) * float64(width+12)
	if behind := light - float64(x+y); !leaving && behind >= 0 && behind < 10 {
		return introLight, cell
	}
	return introSolid, cell
}
