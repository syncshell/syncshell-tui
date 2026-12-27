// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func pulseModel() Model {
	m := sendAll(bannerModel("xps"), tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	m.still, m.rates = false, syncthing.TransferRates{}
	return m
}

// The logo moves only while bytes do, and never stops halfway.
func TestLogoMovesOnlyDuringATransfer(t *testing.T) {
	t.Parallel()
	m := pulseModel()
	if m, command := m.startPulse(); m.pulse != 0 || command != nil {
		t.Error("it moves although nothing is transferred")
	}
	rest := m.headerView(120)
	m.rates.Upload = 1
	m, command := m.startPulse()
	if m.pulse == 0 || command == nil {
		t.Fatal("it does not move during a transfer")
	}
	if again, second := m.startPulse(); second != nil || again.pulseID != m.pulseID {
		t.Error("two lights run at once")
	}
	seen := map[string]bool{}
	step := func() { m, command = m.updatePulse(pulseMsg{m.pulseID}) }
	for range pulseSteps() / 2 {
		seen[m.headerView(120)] = true
		if ansi.Strip(m.logoText(bannerLogo[1])) != bannerLogo[1] {
			t.Fatalf("step %d changes the letters", m.pulse)
		}
		step()
	}
	if len(seen) < pulseSteps()/2-1 {
		t.Errorf("only %d different frames", len(seen))
	}
	m.rates.Upload = 0 // the transfer ends in the middle of the lap
	steps := 0
	for command != nil && steps < 2*pulseSteps() {
		step()
		steps++
	}
	if m.pulse != 0 || steps < pulseSteps()/2-1 || steps > pulseSteps() {
		t.Errorf("%d more steps, now at %d", steps, m.pulse)
	}
	if got := m.headerView(120); got != rest {
		t.Error("it does not rest as before")
	}
	m.rates.Download = 5
	for range pulseSteps() {
		m, command = m.startPulse()
		step()
	}
	if m.pulse == 0 || command == nil {
		t.Error("a long transfer has only one lap")
	}
	m.still, m.pulse = true, 0
	if m, command = m.startPulse(); m.pulse != 0 || command != nil {
		t.Error("-intro=false does not keep it still")
	}
}

func TestLightKeepsTheHeaderInShape(t *testing.T) {
	t.Parallel()
	m := pulseModel()
	for _, size := range [][2]int{{60, 20}, {120, 20}, {120, 40}} {
		m.width, m.height = size[0], size[1]
		for m.pulse = range pulseSteps() + 1 {
			m.screen.current = false
			assertFrameGeometry(t, m.View().Content, m.width, m.height)
		}
	}
}

// A step draws the header alone. That must be the screen that a whole draw gives,
// also after something else has changed.
func TestStepOfTheLightDrawsTheWholeScreen(t *testing.T) {
	t.Parallel()
	for _, theme := range []string{"", "nord", "catppuccin-latte"} {
		for _, height := range []int{20, 40} {
			m := pulseModel()
			m.height, m.rates.Download = height, 9
			if theme != "" {
				m, _ = m.selectTUITheme(theme)
			}
			m, _ = m.startPulse()
			for step := range 3 * pulseSteps() {
				messages := []tea.Msg{pulseMsg{m.pulseID}}
				if step%7 == 3 {
					messages = append(messages, keyPress('j'), pulseMsg{m.pulseID})
				}
				if step%50 == 20 {
					messages = append(messages, keyPress('?'))
				}
				for _, message := range messages {
					next, _ := m.Update(message)
					m = next.(Model)
				}
				if step%7 == 1 && step%50 != 20 && m.screen.below == "" {
					t.Fatalf("%q step %d: drawn as a whole", theme, step)
				}
				fresh := m
				fresh.unchanged, fresh.screen = false, &drawnScreen{}
				if got, want := m.View().Content, fresh.View().Content; got != want {
					t.Fatalf("%q, %d rows, step %d:\n%q\nwant\n%q", theme, height, step, got, want)
				}
			}
		}
	}
}

func BenchmarkPulseFrame(b *testing.B) {
	m := pulseModel()
	for range 90 {
		m.snapshot.Config.Folders = append(m.snapshot.Config.Folders, syncthing.Folder{ID: "x", Label: "a folder"})
	}
	m.pulse, m.headerOnly = 9, true
	_ = m.View()
	for b.Loop() {
		m.screen.current = false // but what is below the header stays
		_ = m.View()
	}
}
