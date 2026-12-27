// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func introModel(at time.Duration) Model {
	m := slotModel()
	m.intro = &introState{started: time.Now(), elapsed: at}
	return m
}

func TestIntroComesAndGoesByItself(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := slotModel()
		without := screen(m)
		m.intro = &introState{}
		start := time.Now()
		m, next := m.updateIntro()
		seen := 0
		for next != nil {
			if strings.Contains(screen(m), "██") {
				seen++
			}
			m, next = m.update(next())
		}
		if took := time.Since(start); took < introGone || took > introGone+time.Second {
			t.Errorf("it took %v", took)
		}
		if m.intro != nil || seen < 100 || screen(m) != without {
			t.Errorf("seen in %d frames, afterwards:\n%s", seen, screen(m))
		}
	})
}

// It must never be in the way: a key ends it and does what it always does.
func TestKeyEndsTheIntroAndStillCounts(t *testing.T) {
	t.Parallel()
	m := sendAll(introModel(introShown), keyPress('p'))
	if m.intro != nil || m.operation != "folder pause" {
		t.Errorf("intro %v, operation %q", m.intro, m.operation)
	}
}

func TestIntroKeepsTheScreenInShape(t *testing.T) {
	t.Parallel()
	for _, icons := range []IconProfile{IconUnicode, IconASCII} {
		for _, size := range [][2]int{{60, 16}, {79, 24}, {120, 36}, {200, 60}} {
			for at := time.Duration(0); at < introGone; at += 100 * time.Millisecond {
				m := introModel(at)
				m.icons = newIconSet(icons)
				m.width, m.height = size[0], size[1]
				lines := strings.Split(m.View().Content, "\n")
				if len(lines) != size[1] {
					t.Fatalf("%s %v at %v: %d lines", icons, size, at, len(lines))
				}
				for _, line := range lines {
					if ansi.StringWidth(line) != size[0] {
						t.Fatalf("%s %v at %v: %d columns: %q", icons, size, at, ansi.StringWidth(line), line)
					}
				}
			}
		}
	}
}

func BenchmarkIntroFrame(b *testing.B) {
	m := introModel(time.Second)
	for b.Loop() {
		m.screen.current = false
		_ = m.View()
	}
}
