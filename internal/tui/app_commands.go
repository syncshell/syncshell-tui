// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// longOperation bounds daemon work that outlasts one ordinary request, such as
// scans, saves with restarts, restores, and support bundles. Shorter requests
// rely on the client's default deadline.
const longOperation = 2 * time.Minute

// eventPollSeconds is how long the daemon holds a poll open without events.
const eventPollSeconds = 30

// eventLimit bounds one poll; a full page means the TUI may have fallen behind.
const eventLimit = 256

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

func hydrateCmd(ctx context.Context, client Client, generation, id int64) tea.Cmd {
	return func() tea.Msg {
		snapshot, err := client.Hydrate(ctx)
		return hydrationMsg{generation: generation, id: id, snapshot: snapshot, err: err}
	}
}

func pollEventsCmd(
	ctx context.Context,
	client Client,
	generation int64,
	cursor int64,
) tea.Cmd {
	return func() tea.Msg {
		pollCtx, cancel := context.WithTimeout(ctx, (eventPollSeconds+10)*time.Second)
		defer cancel()
		events, err := client.Events(pollCtx, cursor, eventLimit, eventPollSeconds, eventTypes)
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
		verb := "resumed"
		if paused {
			verb = "paused"
		}
		return operationMsg{
			generation: generation,
			name:       name,
			success:    noun + " " + verb,
			err:        apply(ctx),
		}
	}
}

func scanCmd(ctx context.Context, client Client, generation int64, folderID string) tea.Cmd {
	return func() tea.Msg {
		requestCtx, cancel := context.WithTimeout(ctx, longOperation)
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
