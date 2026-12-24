// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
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

func (f *firstStartFake) options(installed bool) FirstStart {
	return FirstStart{
		Installed: installed,
		Start: func(context.Context) error {
			f.starts.Add(1)
			return f.startErr
		},
		Connect: func(context.Context) (Client, error) {
			if f.found.Load() {
				return &fakeClient{}, nil
			}
			return nil, errors.New("Syncthing configuration was not found")
		},
	}
}

func firstStartModel(fake *firstStartFake, installed bool) Model {
	m := NewFirstStart(context.Background(), fake.options(installed), Options{})
	m.width, m.height = 120, 35
	return m
}

func screen(m Model) string { return ansi.Strip(m.View().Content) }

// pressS presses s and runs the start command it returns, as Bubble Tea would.
func pressS(m Model) Model {
	next, command := m.Update(keyPress('s'))
	m = next.(Model)
	for command != nil {
		message := command()
		if batch, ok := message.(tea.BatchMsg); ok {
			message = nil
			for _, child := range batch {
				if child == nil {
					continue
				}
				if started, ok := child().(firstStartStartedMsg); ok {
					message = started
				}
			}
		}
		if message == nil {
			break
		}
		next, command = m.Update(message)
		m = next.(Model)
		if _, waiting := message.(firstStartStartedMsg); waiting {
			break // the probe is a timer; tests drive it themselves
		}
	}
	return m
}

func TestFirstStartOffersToStartAndNeverStartsByItself(t *testing.T) {
	t.Parallel()
	fake := &firstStartFake{}
	m := firstStartModel(fake, true)
	if m.Init() != nil || fake.starts.Load() != 0 {
		t.Fatal("Syncthing was started without the key")
	}
	view := screen(m)
	for _, want := range []string{firstStartNeverRan, firstStartExplainer, "s  Start Syncthing", "q quit"} {
		if !strings.Contains(view, want) {
			t.Errorf("screen lacks %q:\n%s", want, view)
		}
	}
	if status := m.programStatus(); status.state != "blocked" || status.kind != "question" {
		t.Fatalf("tab status = %+v", status)
	}
}

func TestFirstStartShowsStartingWithoutAButton(t *testing.T) {
	t.Parallel()
	fake := &firstStartFake{}
	m := pressS(firstStartModel(fake, true))
	view := screen(m)
	if !strings.Contains(view, firstStartStarting) || !strings.Contains(view, firstStartExplainer) ||
		strings.Contains(view, firstStartButton) {
		t.Fatalf("starting screen:\n%s", view)
	}
	if fake.starts.Load() != 1 {
		t.Fatalf("started %d times", fake.starts.Load())
	}
	if m = pressS(m); fake.starts.Load() != 1 {
		t.Fatal("s started Syncthing again while it was starting")
	}
	if status := m.programStatus(); status.state != "working" {
		t.Fatalf("tab status = %+v", status)
	}
}

func TestFirstStartSaysWhyItFailedAndOffersAgain(t *testing.T) {
	t.Parallel()
	fake := &firstStartFake{startErr: errors.New("Unit syncthing.service is masked.")}
	m := pressS(firstStartModel(fake, true))
	view := screen(m)
	for _, want := range []string{firstStartFailed, "Unit syncthing.service is masked.", firstStartButton} {
		if !strings.Contains(view, want) {
			t.Errorf("failure screen lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, firstStartExplainer) {
		t.Error("the reason did not take the explainer's place")
	}
	if status := m.programStatus(); status.state != "error" {
		t.Fatalf("tab status = %+v", status)
	}
	if fake.startErr = nil; pressS(m).first.phase != firstStartRunning || fake.starts.Load() != 2 {
		t.Fatal("s did not try again after the failure")
	}
}

func TestFirstStartWithoutSyncthingOffersNothing(t *testing.T) {
	t.Parallel()
	fake := &firstStartFake{}
	m := pressS(firstStartModel(fake, false))
	view := screen(m)
	if !strings.Contains(view, firstStartMissing) || !strings.Contains(view, firstStartExplainer) ||
		strings.Contains(view, firstStartButton) {
		t.Fatalf("not installed screen:\n%s", view)
	}
	if fake.starts.Load() != 0 {
		t.Fatal("s tried to start a Syncthing that is not installed")
	}
}

func TestFirstStartConnectsOnceTheConfigurationAppears(t *testing.T) {
	t.Parallel()
	fake := &firstStartFake{}
	m := pressS(firstStartModel(fake, true))
	next, _ := m.Update(firstStartFoundMsg{err: errors.New("not yet")})
	if m = next.(Model); m.first == nil {
		t.Fatal("gave up before the configuration appeared")
	}
	next, command := m.Update(firstStartFoundMsg{client: &fakeClient{}})
	m = next.(Model)
	if m.first != nil || m.client == nil || command == nil || !m.loading {
		t.Fatalf("did not connect: first %#v, loading %v", m.first, m.loading)
	}
}

func TestFirstStartGivesUpAfterThirtySeconds(t *testing.T) {
	t.Parallel()
	m := pressS(firstStartModel(&firstStartFake{}, true))
	m.first.deadline = time.Now().Add(-time.Second)
	next, _ := m.Update(firstStartFoundMsg{err: errors.New("not yet")})
	m = next.(Model)
	if m.first.phase != firstStartError || !strings.Contains(screen(m), firstStartNoConfig) {
		t.Fatalf("after 30 s:\n%s", screen(m))
	}
}

func TestFirstStartExplainerWrapsInANarrowTerminal(t *testing.T) {
	t.Parallel()
	m := firstStartModel(&firstStartFake{}, true)
	m.width, m.height = 60, 24
	view := screen(m)
	if !strings.Contains(view, "Syncthing syncs your folders in the background.") ||
		!strings.Contains(view, "Syncshell shows and controls it.") {
		t.Fatalf("explainer lost in a narrow terminal:\n%s", view)
	}
}
