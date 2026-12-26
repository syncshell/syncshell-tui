// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

// ticks counts the ticks of the spinner that a command brings.
func ticks(command tea.Cmd) int {
	if command == nil {
		return 0
	}
	switch message := command().(type) {
	case spinner.TickMsg:
		return 1
	case tea.BatchMsg:
		count := 0
		for _, one := range message {
			count += ticks(one)
		}
		return count
	}
	return 0
}

// Beside a running change the spinner stood still, as if the TUI hung. It must
// turn there, with one tick at a time, and cost nothing when it is not shown.
func TestSpinnerTurnsWhileSomethingRuns(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.ticking = false
	step := func(message tea.Msg) int {
		next, command := m.Update(message)
		m = next.(Model)
		return ticks(command)
	}
	if count := step(tea.WindowSizeMsg{Width: 120, Height: 36}); count != 0 {
		t.Fatalf("%d ticks while nothing runs", count)
	}
	next, _ := m.Update(keyPress('p'))
	m = next.(Model)
	if m.operation == "" || !m.ticking {
		t.Fatal("the spinner does not start with a change")
	}
	if count := step(tea.WindowSizeMsg{Width: 120, Height: 36}); count != 0 {
		t.Errorf("%d more ticks beside the one on its way", count)
	}
	before := m.loadingSpinner.View()
	if count := step(m.loadingSpinner.Tick()); count != 1 || m.loadingSpinner.View() == before || m.unchanged {
		t.Errorf("after a tick: %d more, shown %q, before %q", count, m.loadingSpinner.View(), before)
	}
	m.operation = ""
	if count := step(m.loadingSpinner.Tick()); count != 0 || m.ticking || !m.unchanged {
		t.Errorf("after the end: %d ticks, ticking %t, drawn again %t", count, m.ticking, !m.unchanged)
	}
	m.conflicts.loading = true
	if count := step(tea.WindowSizeMsg{Width: 120, Height: 36}); count != 1 {
		t.Errorf("%d ticks for the search for conflicts, want 1", count)
	}
}
