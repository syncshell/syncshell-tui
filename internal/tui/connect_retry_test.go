// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func failedFirstConnection(t *testing.T) (Model, bool) {
	t.Helper()
	m := New(context.Background(), &fakeClient{}, Options{})
	m.width, m.height = 100, 30
	m.loading = true
	next, command := m.Update(hydrationMsg{generation: m.generation, id: m.hydrationID,
		err: errors.New("connection refused")})
	return next.(Model), command != nil
}

// C3: a first failed connection waited for r; Syncthing may still be starting.
func TestFirstConnectionFailureRetriesByItself(t *testing.T) {
	t.Parallel()
	if _, scheduled := failedFirstConnection(t); !scheduled {
		t.Fatal("no retry was scheduled after the first failure")
	}
}

// The retry must not flip the screen to "Loading" and back.
func TestRetryKeepsTheFailureScreen(t *testing.T) {
	t.Parallel()
	m, _ := failedFirstConnection(t)
	m, _ = m.startHydration() // the scheduled retry runs
	view := ansi.Strip(m.View().Content)
	if !m.loading || !strings.Contains(view, "Connection failed") ||
		!strings.Contains(view, retryingText) || strings.Contains(view, "Loading folders") {
		t.Fatalf("screen during a retry:\n%s", view)
	}
}

func TestRRetriesAtOnce(t *testing.T) {
	t.Parallel()
	m, _ := failedFirstConnection(t)
	id := m.hydrationID
	m = sendAll(m, keyPress('r'))
	if !m.loading || m.hydrationID == id {
		t.Fatal("r did not retry at once")
	}
}

func TestRetryThatConnectsLeavesTheFailureScreen(t *testing.T) {
	t.Parallel()
	m, _ := failedFirstConnection(t)
	m, _ = m.startHydration()
	m = sendAll(m, hydrationMsg{generation: m.generation, id: m.hydrationID})
	view := ansi.Strip(m.View().Content)
	if m.linkErr != nil || strings.Contains(view, "Connection failed") {
		t.Fatalf("after connecting:\n%s", view)
	}
}
