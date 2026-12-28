// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

// Package textdiff puts the lines of two texts side by side.
package textdiff

import (
	"strings"
	"unicode/utf8"
)

// Kind says how the two sides of a row differ.
type Kind uint8

const (
	Same Kind = iota
	Changed
	LeftOnly
	RightOnly
)

// Row is one line of each side. A side that is not there has the number 0.
type Row struct {
	Kind        Kind
	Left, Right string
	LeftNumber  int
	RightNumber int
}

// maxEdits bounds time and memory. Texts that differ more than that have little
// in common, so everything between their equal ends counts as changed.
const maxEdits = 2000

// IsText tells whether the content can be shown as lines.
func IsText(content []byte) bool {
	return utf8.Valid(content) && !strings.ContainsRune(string(content), 0)
}

// StartsAsText is IsText for the first bytes of a file, which may end in the
// middle of a letter.
func StartsAsText(start []byte) bool {
	for cut := 1; cut < utf8.UTFMax && cut <= len(start); cut++ {
		if last := start[len(start)-cut:]; utf8.RuneStart(last[0]) {
			if !utf8.FullRune(last) {
				start = start[:len(start)-cut]
			}
			break
		}
	}
	return IsText(start)
}

// Compare lines up two texts. The kind of line ending does not count as a
// difference of each line; Endings tells about it.
func Compare(left, right string) []Row {
	a, b := split(left), split(right)
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	rows := make([]Row, 0, max(len(a), len(b)))
	same := func(i, j int) { rows = append(rows, Row{Same, a[i], b[j], i + 1, j + 1}) }
	for i := range start {
		same(i, i)
	}
	i, j := start, start
	for _, match := range append(matches(a[start:endA], b[start:endB]), [2]int{endA - start, endB - start}) {
		rows = appendChanged(rows, a, b, i, j, start+match[0], start+match[1])
		i, j = start+match[0], start+match[1]
		if i < endA && j < endB {
			same(i, j)
			i++
			j++
		}
	}
	for ; i < len(a); i, j = i+1, j+1 {
		same(i, j)
	}
	return rows
}

// Endings tells whether the texts differ in how their lines end.
func Endings(left, right string) bool {
	return strings.Contains(left, "\r\n") != strings.Contains(right, "\r\n") ||
		strings.HasSuffix(left, "\n") != strings.HasSuffix(right, "\n")
}

func split(text string) []string {
	text = strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// appendChanged pairs the lines between two matches.
func appendChanged(rows []Row, a, b []string, i, j, endA, endB int) []Row {
	for i < endA || j < endB {
		switch {
		case i < endA && j < endB:
			rows = append(rows, Row{Changed, a[i], b[j], i + 1, j + 1})
			i++
			j++
		case i < endA:
			rows = append(rows, Row{Kind: LeftOnly, Left: a[i], LeftNumber: i + 1})
			i++
		default:
			rows = append(rows, Row{Kind: RightOnly, Right: b[j], RightNumber: j + 1})
			j++
		}
	}
	return rows
}

// matches are the lines that both have, in order: the fewest edits after Myers.
func matches(a, b []string) [][2]int {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	limit := min(len(a)+len(b), maxEdits)
	reach := make([]int, 2*limit+2) // the furthest line of a, for each diagonal
	var trace [][]int
	for edits := 0; edits <= limit; edits++ {
		trace = append(trace, append([]int(nil), reach[limit-edits:limit+edits+2]...))
		for diagonal := -edits; diagonal <= edits; diagonal += 2 {
			at := limit + diagonal
			var x int
			if diagonal == -edits || diagonal != edits && reach[at-1] < reach[at+1] {
				x = reach[at+1]
			} else {
				x = reach[at-1] + 1
			}
			y := x - diagonal
			for x < len(a) && y < len(b) && a[x] == b[y] {
				x++
				y++
			}
			reach[at] = x
			if x >= len(a) && y >= len(b) {
				return walkBack(trace, len(a), len(b))
			}
		}
	}
	return nil
}

func walkBack(trace [][]int, x, y int) [][2]int {
	var found [][2]int
	for edits := len(trace) - 1; edits >= 0; edits-- {
		// The copy starts at the diagonal -edits.
		reach := func(diagonal int) int { return trace[edits][diagonal+edits] }
		diagonal := x - y
		before := diagonal - 1
		if diagonal == -edits || diagonal != edits && reach(diagonal-1) < reach(diagonal+1) {
			before = diagonal + 1
		}
		fromX, fromY := 0, 0
		if edits > 0 {
			fromX = reach(before)
			fromY = fromX - before
		}
		for x > fromX && y > fromY {
			x--
			y--
			found = append(found, [2]int{x, y})
		}
		x, y = fromX, fromY
	}
	for i, j := 0, len(found)-1; i < j; i, j = i+1, j-1 {
		found[i], found[j] = found[j], found[i]
	}
	return found
}
