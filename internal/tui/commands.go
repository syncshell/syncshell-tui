// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

const eventBufferSize = 1000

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
	err        error
}

type reconcileMsg struct {
	generation int64
	id         int64
}

func hydrateCmd(ctx context.Context, client client, generation, id int64) tea.Cmd {
	return func() tea.Msg {
		requestCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		snapshot, err := client.Hydrate(requestCtx)
		return hydrationMsg{generation: generation, id: id, snapshot: snapshot, err: err}
	}
}

func pollEventsCmd(
	ctx context.Context,
	client client,
	generation int64,
	cursor int64,
) tea.Cmd {
	return func() tea.Msg {
		previous := cursor
		events, err := client.Events(ctx, cursor, 256, 30, nil)
		if err != nil {
			return eventsMsg{generation: generation, cursor: cursor, err: err}
		}
		for _, event := range events {
			if event.ID > cursor {
				cursor = event.ID
			}
		}
		// Filtered event IDs can skip normally; only a buffer-sized jump proves
		// that reconciliation may have missed retained events.
		gap := len(events) > 0 && previous >= 0 &&
			events[0].ID-previous > eventBufferSize
		return eventsMsg{generation: generation, events: events, cursor: cursor, gap: gap}
	}
}

func reconcileAfterCmd(generation, id int64, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return reconcileMsg{generation: generation, id: id}
	})
}

func pauseFolderCmd(
	ctx context.Context,
	client client,
	generation int64,
	folderID string,
	paused bool,
) tea.Cmd {
	return func() tea.Msg {
		requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		err := client.SetFolderPaused(requestCtx, folderID, paused)
		verb := "resumed"
		if paused {
			verb = "paused"
		}
		return operationMsg{
			generation: generation,
			name:       "folder pause",
			success:    "Folder " + verb,
			err:        err,
		}
	}
}

func pauseDeviceCmd(
	ctx context.Context,
	client client,
	generation int64,
	deviceID string,
	paused bool,
) tea.Cmd {
	return func() tea.Msg {
		requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		err := client.SetDevicePaused(requestCtx, deviceID, paused)
		verb := "resumed"
		if paused {
			verb = "paused"
		}
		return operationMsg{
			generation: generation,
			name:       "device pause",
			success:    "Device " + verb,
			err:        err,
		}
	}
}

func scanCmd(ctx context.Context, client client, generation int64, folderID string) tea.Cmd {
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
