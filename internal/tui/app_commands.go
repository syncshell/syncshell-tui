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
// scans, saves with restarts, and restores. Shorter requests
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
	rest       tea.Cmd // reads what the snapshot still lacks; nil: complete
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
		func() error { client.HydrateDevices(ctx, &snapshot); return nil },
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

// scanCmd requests a scan of one folder, or of all with an empty folderID.
func scanCmd(ctx context.Context, client Client, generation int64, folderID string) tea.Cmd {
	success := "Folder scan requested"
	if folderID == "" {
		success = "Scan of all folders requested"
	}
	return func() tea.Msg {
		return operationMsg{
			generation: generation,
			name:       "folder scan",
			success:    success,
			err:        requestScan(ctx, client, folderID),
		}
	}
}

// scanAnswerWait is how long a scan request may take to fail. Syncthing answers
// db/scan only once the scan ends, so a request still open after this has been
// accepted; folder state events report the rest.
const scanAnswerWait = 3 * time.Second

// requestScan returns early errors, such as an unknown folder, and otherwise
// leaves the request running so the scan never holds the operation slot.
func requestScan(ctx context.Context, client Client, folderID string) error {
	done := make(chan error, 1)
	go func() {
		requestCtx, cancel := context.WithTimeout(ctx, longOperation)
		defer cancel()
		done <- client.Scan(requestCtx, folderID, "")
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(scanAnswerWait):
		return nil
	}
}
