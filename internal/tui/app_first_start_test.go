// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// firstStartFake stands in for the real start; nothing is executed.
type firstStartFake struct {
	starts   atomic.Int32
	startErr error
	found    atomic.Bool
}

func firstStartModel(fake *firstStartFake, installed bool) Model {
	m := NewFirstStart(context.Background(), FirstStart{
		Installed: installed,
		Start: func() error {
			fake.starts.Add(1)
			return fake.startErr
		},
		Connect: func(context.Context) (Client, error) {
			if fake.found.Load() {
				return &fakeClient{}, nil
			}
			return nil, errors.New("Syncthing configuration was not found")
		},
	}, Options{})
	m.width, m.height = 120, 35
	return m
}

func screen(m Model) string { return ansi.Strip(m.View().Content) }

// pressS presses s and hands the answer of the start back, as Bubble Tea
// would; the next look for the configuration is a timer the tests skip.
func pressS(m Model) Model {
	next, command := m.Update(keyPress('s'))
	m = next.(Model)
	if command == nil {
		return m
	}
	messages := []tea.Msg{command()}
	if batch, ok := messages[0].(tea.BatchMsg); ok {
		messages = nil
		for _, child := range batch {
			if child != nil {
				messages = append(messages, child())
			}
		}
	}
	for _, message := range messages {
		if answer, ok := message.(firstStartMsg); ok {
			next, _ = m.Update(answer)
			m = next.(Model)
		}
	}
	return m
}

func TestFirstStartStartsOnlyOnTheKey(t *testing.T) {
	t.Parallel()
	fake := &firstStartFake{}
	m := firstStartModel(fake, true)
	for _, command := range m.Init()().(tea.BatchMsg) {
		command()
	}
	if fake.starts.Load() != 0 {
		t.Fatal("Syncthing was started without the key")
	}
	for _, want := range []string{firstStartNeverRan, firstStartExplainer, "s  Start Syncthing", "q quit"} {
		if !strings.Contains(screen(m), want) {
			t.Errorf("screen lacks %q:\n%s", want, screen(m))
		}
	}
	if m.programStatus().state != "blocked" {
		t.Fatalf("tab status = %+v", m.programStatus())
	}
	m = pressS(m)
	if fake.starts.Load() != 1 || !strings.Contains(screen(m), firstStartStarting) || strings.Contains(screen(m), "Start Syncthing ") {
		t.Fatalf("after s, %d starts:\n%s", fake.starts.Load(), screen(m))
	}
	if pressS(m); fake.starts.Load() != 1 {
		t.Fatal("s started Syncthing a second time while it was starting")
	}
}

func TestFirstStartSaysWhyItFailedAndOffersAgain(t *testing.T) {
	t.Parallel()
	fake := &firstStartFake{startErr: errors.New("Unit syncthing.service is masked.")}
	m := pressS(firstStartModel(fake, true))
	if view := screen(m); !strings.Contains(view, firstStartFailed) || !strings.Contains(view, "Unit syncthing.service is masked.") ||
		!strings.Contains(view, "Start Syncthing") {
		t.Fatalf("failure screen:\n%s", view)
	}
	if pressS(m); fake.starts.Load() != 2 {
		t.Fatal("s did not try again after a failure")
	}
}

func TestFirstStartWithoutSyncthingOffersNothing(t *testing.T) {
	t.Parallel()
	fake := &firstStartFake{}
	m := pressS(firstStartModel(fake, false))
	if fake.starts.Load() != 0 || !strings.Contains(screen(m), firstStartMissing) || strings.Contains(screen(m), "Start Syncthing") {
		t.Fatalf("%d starts:\n%s", fake.starts.Load(), screen(m))
	}
}

func TestFirstStartConnectsOnceTheConfigurationAppears(t *testing.T) {
	t.Parallel()
	fake := &firstStartFake{}
	m := pressS(firstStartModel(fake, true))
	fake.found.Store(true)
	next, _ := m.Update(firstStartMsg{client: &fakeClient{}})
	if m = next.(Model); m.first != nil || m.client == nil {
		t.Fatal("the TUI did not connect once Syncthing answered")
	}
}

func TestFirstStartGivesUpAfterThirtySeconds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := firstStartModel(&firstStartFake{}, true)
		m, command := m.updateFirstStartKey("s")
		start := time.Now()
		for m.first.phase == firstStartRunning && command != nil && time.Since(start) < 2*firstStartWaitLimit {
			m, command, _ = m.updateFirstStart(command())
		}
		waited := time.Since(start)
		if m.first.phase != firstStartError || !strings.Contains(screen(m), firstStartTimedOut) {
			t.Fatalf("after %v:\n%s", waited, screen(m))
		}
		if waited < firstStartWaitLimit || waited > firstStartWaitLimit+2*time.Second || command != nil {
			t.Errorf("gave up after %v, still looking: %t", waited, command != nil)
		}
	})
}
