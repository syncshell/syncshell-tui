// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// Refresh cadence of the daemon state.
const (
	reconcileInterval   = 30 * time.Second // periodic full reload
	retryInterval       = 2 * time.Second  // after a failed reload or poll
	restartPollInterval = time.Second      // while waiting for a restart
	restartWaitLimit    = 2 * time.Minute
	// eventRefreshInterval spaces event-driven full reloads so a burst of
	// config or connection events costs one hydration, not one per batch.
	eventRefreshInterval = 2 * time.Second
)

// linkState is the daemon connection. Down covers connecting, offline, and
// stale; the header tells them apart by updatedAt and err.
type linkState int

const (
	linkDown linkState = iota
	linkOnline
	linkReconnect // connection settings changed; only a TUI restart reconnects
	linkShutdown
)

// ended reports a connection this TUI session will not re-establish.
func (l linkState) ended() bool { return l == linkReconnect || l == linkShutdown }

// restartWait tracks a requested daemon restart until a new start time shows.
type restartWait struct {
	start    time.Time
	deadline time.Time
}

type hydrationMsg struct {
	generation int64
	id         int64
	snapshot   syncthing.Snapshot
	err        error
	rest       tea.Cmd // reads what the snapshot still lacks; nil: complete
}

type reconcileMsg struct {
	generation int64
	id         int64
}

func (m Model) startHydration() (Model, tea.Cmd) {
	if m.link.ended() {
		return m, nil
	}
	if m.loading {
		m.dirty = true
		return m, nil
	}
	// Without a connection the failure stays on screen during retries, so
	// nothing flickers between loading and failed. When Syncthing answers
	// again, it may take long for all states: the names come first.
	hydrate := firstHydrationCmd
	if m.link == linkOnline {
		m.linkErr = nil
		hydrate = hydrateCmd
	} else {
		m.progressDue = true // events may be lost
	}
	m.loading, m.refreshDue = true, false
	m.hydrationID++
	return m, hydrate(m.ctx, m.client, m.generation, m.hydrationID)
}

func hydrateCmd(ctx context.Context, client Client, generation, id int64) tea.Cmd {
	return func() tea.Msg {
		snapshot, err := client.Hydrate(ctx, eventTypes)
		return hydrationMsg{generation: generation, id: id, snapshot: snapshot, err: err}
	}
}

// firstHydrationCmd delivers the state in parts, so that the names show before
// hundreds of states are read. Later reloads replace everything at once.
func firstHydrationCmd(ctx context.Context, client Client, generation, id int64) tea.Cmd {
	var snapshot syncthing.Snapshot
	parts := []func() error{
		func() (err error) { snapshot, err = client.HydrateBase(ctx, eventTypes); return err },
		func() error { return client.HydrateDetails(ctx, &snapshot) },
		func() error { client.HydrateFolders(ctx, &snapshot); return nil },
	}
	var read func(part int) tea.Cmd
	read = func(part int) tea.Cmd {
		return func() tea.Msg {
			if err := parts[part](); err != nil {
				return hydrationMsg{generation: generation, id: id, err: err}
			}
			msg := hydrationMsg{generation: generation, id: id, snapshot: snapshot}
			if part+1 < len(parts) {
				msg.rest = read(part + 1)
			}
			return msg
		}
	}
	return read(0)
}

func (m Model) updateHydration(msg hydrationMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.id != m.hydrationID {
		return m, nil
	}
	if msg.rest != nil {
		// Still loading, so a reload waits. So do the events: none is lost, as
		// the cursor is older than every part.
		m.takeSnapshot(msg.snapshot)
		m.link, m.linkErr, m.updatedAt = linkOnline, nil, time.Now()
		m.keepSelections()
		m.keepNoticeSelection()
		return m, msg.rest
	}
	m.loading = false
	if m.feedback.text == refreshingFeedback {
		m.feedback = footerNote{}
	}
	if msg.err != nil {
		m.link = linkDown
		m.linkErr = msg.err
		m.expireRestart()
		// Also before the first connection: Syncthing may still be starting.
		return m.scheduleReconcile(retryInterval)
	}
	m.takeSnapshot(msg.snapshot)
	m.link = linkOnline
	m.linkErr = nil
	m.updatedAt = time.Now()
	m.keepSelections()
	m.keepNoticeSelection()
	if m.restart != nil {
		if started := m.snapshot.System.StartTime; !started.IsZero() && !started.Equal(m.restart.start) {
			m.feedback = footerNote{text: "Syncthing restart completed", role: roleSuccess}
			m.operation = ""
			m.restart = nil
		} else {
			m.expireRestart()
		}
	}
	var progress tea.Cmd
	m, progress = m.readProgress()
	commands := []tea.Cmd{progress}
	if m.activeTab == conflictsTab && !m.conflicts.loaded { // the first tab, after tui.toml
		var look tea.Cmd
		m, look = m.loadConflicts("")
		commands = append(commands, look)
	}
	if !m.polling {
		m.polling = true
		commands = append(commands,
			pollEventsCmd(m.ctx, m.client, m.generation, m.snapshot.Cursor))
	}
	if !m.ratesAsked {
		m.ratesAsked = true // for as long as this link lasts
		commands = append(commands, ratesAfterCmd(m.generation, 0))
	}
	reconcileDelay := reconcileInterval
	if m.refreshDue {
		reconcileDelay = eventRefreshInterval // this read may be older than the event
	}
	if m.restart != nil {
		reconcileDelay = restartPollInterval
	}
	var reconcile tea.Cmd
	m, reconcile = m.scheduleReconcile(reconcileDelay)
	commands = append(commands, reconcile)
	if m.dirty {
		m.dirty = false
		var refresh tea.Cmd
		m, refresh = m.startHydration()
		commands = append(commands, refresh)
	}
	if !m.hostCheckStarted {
		m.hostCheckStarted = true
		commands = append(commands, verifyHostCmd(m.ctx, m.client, m.generation))
	}
	return m, tea.Batch(commands...)
}

// takeSnapshot keeps how complete the devices are, which has its own way.
func (m *Model) takeSnapshot(snapshot syncthing.Snapshot) {
	snapshot.Completion = m.snapshot.Completion
	m.snapshot = snapshot
}

// expireRestart stops waiting for a daemon that never started again, so the
// wait cannot block other actions forever.
func (m *Model) expireRestart() {
	if m.restart == nil || !time.Now().After(m.restart.deadline) {
		return
	}
	m.err = errors.New("restart was requested but a new daemon start was not observed")
	m.operation = ""
	m.restart = nil
}

// refreshSoon starts a full reload, or defers it until eventRefreshInterval
// has passed since the last one.
func (m Model) refreshSoon() (Model, tea.Cmd) {
	if wait := time.Until(m.updatedAt.Add(eventRefreshInterval)); wait > 0 {
		m.refreshDue = true
		return m.scheduleReconcile(wait)
	}
	return m.startHydration()
}

func (m Model) scheduleReconcile(delay time.Duration) (Model, tea.Cmd) {
	m.reconcileID++
	return m, reconcileAfterCmd(m.generation, m.reconcileID, delay)
}

func reconcileAfterCmd(generation, id int64, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return reconcileMsg{generation: generation, id: id}
	})
}
