// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// eventLimit bounds one poll; a full page means the TUI may have fallen behind.
const eventLimit = 256

// eventRefreshInterval spaces event-driven full reloads so a burst of config
// or connection events costs one hydration, not one per batch.
const eventRefreshInterval = 2 * time.Second

// eventTypes are the events the TUI renders; others are filtered by the daemon.
var eventTypes = []string{
	"ConfigSaved", "DeviceConnected", "DeviceDisconnected", "DevicePaused",
	"DeviceResumed", "DownloadProgress", "FolderCompletion", "FolderPaused",
	"FolderResumed", "FolderSummary", "PendingDevicesChanged",
	"PendingFoldersChanged", "StateChanged",
}

type hydrationMsg struct {
	generation int64
	id         int64
	snapshot   syncthing.Snapshot
	err        error
}

type eventsMsg struct {
	generation int64
	events     []syncthing.Event
	cursor     int64
	gap        bool
	err        error
}

type operationMsg struct {
	generation int64
	name       string
	success    string
	lifecycle  string // restart or shutdown when the daemon itself was asked
	err        error
}

type reconcileMsg struct {
	generation int64
	id         int64
}

func hydrateCmd(ctx context.Context, client sessionClient, generation, id int64) tea.Cmd {
	return func() tea.Msg {
		requestCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		snapshot, err := client.Hydrate(requestCtx)
		return hydrationMsg{generation: generation, id: id, snapshot: snapshot, err: err}
	}
}

func pollEventsCmd(
	ctx context.Context,
	client sessionClient,
	generation int64,
	cursor int64,
) tea.Cmd {
	return func() tea.Msg {
		events, err := client.Events(ctx, cursor, eventLimit, 30, eventTypes)
		if err != nil {
			return eventsMsg{generation: generation, cursor: cursor, err: err}
		}
		for _, event := range events {
			if event.ID > cursor {
				cursor = event.ID
			}
		}
		return eventsMsg{
			generation: generation, events: events, cursor: cursor,
			gap: len(events) == eventLimit,
		}
	}
}

func reconcileAfterCmd(generation, id int64, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return reconcileMsg{generation: generation, id: id}
	})
}

func pauseCmd(
	ctx context.Context,
	generation int64,
	name string,
	noun string,
	paused bool,
	apply func(context.Context) error,
) tea.Cmd {
	return func() tea.Msg {
		requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		verb := "resumed"
		if paused {
			verb = "paused"
		}
		return operationMsg{
			generation: generation,
			name:       name,
			success:    noun + " " + verb,
			err:        apply(requestCtx),
		}
	}
}

func scanCmd(ctx context.Context, client sessionClient, generation int64, folderID string) tea.Cmd {
	return func() tea.Msg {
		requestCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		err := client.Scan(requestCtx, folderID, "")
		return operationMsg{
			generation: generation,
			name:       "folder scan",
			success:    "Folder scan started",
			err:        err,
		}
	}
}
