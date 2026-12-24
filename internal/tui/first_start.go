// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// First start: Syncthing has no configuration in the default places, so it
// never ran for this user. The TUI offers to start it and never starts it by
// itself; once a configuration appears it connects the usual way.

// FirstStart is how the TUI reaches a Syncthing that never ran. main supplies
// the real commands; tests supply stand-ins.
type FirstStart struct {
	Installed bool
	// Start starts Syncthing once; it does not enable a start at login.
	Start func() error
	// Connect returns a client once Syncthing has a configuration.
	Connect func(context.Context) (Client, error)
}

// Words shared with the tray app and the GUI.
const (
	firstStartNeverRan  = "Syncthing isn't running on this computer yet."
	firstStartMissing   = "Syncthing isn't installed on this computer."
	firstStartStarting  = "Starting Syncthing..."
	firstStartFailed    = "Syncthing couldn't be started."
	firstStartExplainer = "Syncthing syncs your folders in the background. Syncshell shows and controls it."
	firstStartButton    = "Start Syncthing"
	firstStartTimedOut  = "It did not answer in time."
	firstStartWaitLimit = 30 * time.Second
)

type firstStartPhase int

const (
	firstStartReady firstStartPhase = iota
	firstStartRunning
	firstStartError
	firstStartNotInstalled
)

type firstStartState struct {
	options  FirstStart
	phase    firstStartPhase
	reason   string
	deadline time.Time
}

// firstStartMsg is the answer to a start or to a look for its configuration.
type firstStartMsg struct {
	client Client
	err    error // the start failed
}

// NewFirstStart creates a root model for a computer where Syncthing never ran.
func NewFirstStart(parent context.Context, first FirstStart, options Options) Model {
	m := New(parent, nil, options)
	m.first = &firstStartState{options: first}
	if !first.Installed {
		m.first.phase = firstStartNotInstalled
	}
	return m
}

// updateFirstStartKey starts Syncthing on s, and only then.
func (m Model) updateFirstStartKey(value string) (Model, tea.Cmd) {
	first := m.first
	if value != "s" || (first.phase != firstStartReady && first.phase != firstStartError) {
		return m, nil
	}
	first.phase, first.reason = firstStartRunning, ""
	first.deadline = time.Now().Add(firstStartWaitLimit)
	options, ctx := first.options, m.ctx
	return m, func() tea.Msg {
		if err := options.Start(); err != nil {
			return firstStartMsg{err: err}
		}
		client, _ := options.Connect(ctx)
		return firstStartMsg{client: client}
	}
}

// updateFirstStart handles the first-start messages; handled is false for
// messages the normal update path still needs, such as keys.
func (m Model) updateFirstStart(message tea.Msg) (Model, tea.Cmd, bool) {
	first := m.first
	switch msg := message.(type) {
	case firstStartMsg:
		switch {
		case first.phase != firstStartRunning:
		case msg.err != nil:
			first.phase, first.reason = firstStartError, msg.err.Error()
		case msg.client != nil:
			m.client, m.first, m.loading = msg.client, nil, false
			model, command := m.startHydration()
			return model, tea.Batch(command, model.loadingSpinner.Tick), true
		case time.Now().After(first.deadline):
			first.phase, first.reason = firstStartError, firstStartTimedOut
		default:
			connect, ctx := first.options.Connect, m.ctx
			return m, tea.Tick(time.Second, func(time.Time) tea.Msg {
				client, _ := connect(ctx)
				return firstStartMsg{client: client}
			}), true
		}
		return m, nil, true
	case tea.MouseClickMsg:
		return m, nil, true // there is no client to act on yet
	}
	return m, nil, false
}

func (m Model) firstStartView(layout screenLayout) string {
	logo := startLogo
	if layout.width < 72 || layout.height < 20 {
		logo = []string{"SYNCSHELL"}
	}
	lines := make([]string, 0, len(logo)+8)
	for _, line := range logo {
		lines = append(lines, m.styles.accent.Render(centerCell(line, layout.width)))
	}
	headline, headlineStyle := firstStartNeverRan, m.styles.warning.Bold(true)
	// The explainer is read, not a hint, so it takes the normal text color.
	detail, detailStyle := firstStartExplainer, m.styles.text
	button := true
	switch m.first.phase {
	case firstStartRunning:
		headline, button = firstStartStarting, false
	case firstStartError:
		headline, headlineStyle = firstStartFailed, m.styles.danger
		detail = sanitize(m.first.reason)
	case firstStartNotInstalled:
		headline, button = firstStartMissing, false
	}
	lines = append(lines, "", headlineStyle.Render(centerCell(headline, layout.width)))
	// The explainer may wrap in a narrow terminal; the reason replaces it.
	for _, line := range wrappedLines(detail, max(20, layout.width-4)) {
		lines = append(lines, detailStyle.Render(centerCell(line, layout.width)))
	}
	keys := m.styles.muted.Render("q quit")
	if button {
		keys = m.styles.primaryKey.Render(" s  "+firstStartButton+" ") + m.styles.muted.Render("   q quit")
	}
	lines = append(lines, "", centerCell(keys, layout.width))
	return centeredBlock(lines, layout.width, layout.height)
}

func wrappedLines(text string, width int) []string {
	return strings.Split(ansi.Wordwrap(text, width, ""), "\n")
}

// firstStartStatus is the tab status while Syncthing is not yet reachable.
func (m Model) firstStartStatus() programStatus {
	switch m.first.phase {
	case firstStartRunning:
		return programStatus{"working", firstStartStarting}
	case firstStartError:
		return programStatus{"error", firstStartFailed + " " + m.first.reason}
	case firstStartNotInstalled:
		return programStatus{"error", firstStartMissing}
	}
	return programStatus{"blocked", firstStartNeverRan}
}
