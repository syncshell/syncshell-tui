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
	Start func(context.Context) error
	// Connect finds the configuration and returns a client, or an error while
	// there is none yet.
	Connect func(context.Context) (Client, error)
}

// Words shared with the tray app and the GUI.
const (
	firstStartNeverRan   = "Syncthing isn't running on this computer yet."
	firstStartMissing    = "Syncthing isn't installed on this computer."
	firstStartStarting   = "Starting Syncthing..."
	firstStartFailed     = "Syncthing couldn't be started."
	firstStartExplainer  = "Syncthing syncs your folders in the background. Syncshell shows and controls it."
	firstStartButton     = "Start Syncthing"
	firstStartWaitLimit  = 30 * time.Second
	firstStartProbeEvery = time.Second
	firstStartNoConfig   = "no configuration appeared within 30 seconds"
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

type firstStartStartedMsg struct{ err error }

type firstStartProbeMsg struct{}

type firstStartFoundMsg struct {
	client Client
	err    error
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

func (m Model) updateFirstStartKey(value string) (Model, tea.Cmd) {
	first := m.first
	if value != "s" || (first.phase != firstStartReady && first.phase != firstStartError) {
		return m, nil
	}
	first.phase, first.reason = firstStartRunning, ""
	first.deadline = time.Now().Add(firstStartWaitLimit)
	start, ctx := first.options.Start, m.ctx
	return m, func() tea.Msg { return firstStartStartedMsg{err: start(ctx)} }
}

// updateFirstStart handles the first-start messages; handled is false for
// messages the normal update path still needs, such as keys.
func (m Model) updateFirstStart(message tea.Msg) (Model, tea.Cmd, bool) {
	first := m.first
	switch msg := message.(type) {
	case firstStartStartedMsg:
		if msg.err != nil {
			first.phase, first.reason = firstStartError, msg.err.Error()
			return m, nil, true
		}
		return m, m.probeFirstStart(), true
	case firstStartProbeMsg:
		connect, ctx := first.options.Connect, m.ctx
		return m, func() tea.Msg {
			client, err := connect(ctx)
			return firstStartFoundMsg{client: client, err: err}
		}, true
	case firstStartFoundMsg:
		if first.phase != firstStartRunning {
			return m, nil, true
		}
		if msg.err == nil && msg.client != nil {
			m.client, m.first = msg.client, nil
			m.loading = false
			model, command := m.startHydration()
			return model, tea.Batch(command, model.loadingSpinner.Tick), true
		}
		if time.Now().After(first.deadline) {
			first.phase, first.reason = firstStartError, firstStartNoConfig
			return m, nil, true
		}
		return m, m.probeFirstStart(), true
	case tea.MouseClickMsg:
		return m, nil, true
	}
	return m, nil, false
}

func (m Model) probeFirstStart() tea.Cmd {
	return tea.Tick(firstStartProbeEvery, func(time.Time) tea.Msg { return firstStartProbeMsg{} })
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
		return programStatus{state: "working", progress: -1, msg: firstStartStarting}
	case firstStartError:
		return programStatus{state: "error", progress: -1,
			msg: firstStartFailed + " " + m.first.reason}
	case firstStartNotInstalled:
		return programStatus{state: "blocked", progress: -1, msg: firstStartMissing}
	}
	return programStatus{state: "blocked", kind: "question", progress: -1, msg: firstStartNeverRan}
}
