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
	// settle puts a successful write into the snapshot until a read after
	// it arrives.
	settle func(*syncthing.Snapshot)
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
	settle func(*syncthing.Snapshot),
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
			settle:     settle,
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
		late, err := requestScan(ctx, client, folderID)
		result := operationMsg{generation: generation, name: "folder scan", success: success, err: err}
		if late == nil {
			return result
		}
		return scanAcceptedMsg{result: result, late: late}
	}
}

// scanAcceptedMsg is a scan still running after scanAnswerWait; late gets its
// answer, so a failure that comes later is still told.
type scanAcceptedMsg struct {
	result operationMsg
	late   <-chan error
}

type lateScanMsg struct {
	generation int64
	err        error
}

func waitLateScan(generation int64, late <-chan error) tea.Cmd {
	return func() tea.Msg { return lateScanMsg{generation: generation, err: <-late} }
}

// scanAnswerWait is how long a scan request may take to fail. Syncthing answers
// db/scan only once the scan ends, so a request still open after this has been
// accepted; folder state events report the rest.
const scanAnswerWait = 3 * time.Second

// requestScan returns early errors, such as an unknown folder, and otherwise
// leaves the request running so the scan never holds the operation slot; late
// then gets its answer.
func requestScan(ctx context.Context, client Client, folderID string) (late <-chan error, err error) {
	done := make(chan error, 1)
	go func() {
		requestCtx, cancel := context.WithTimeout(ctx, longOperation)
		defer cancel()
		done <- client.Scan(requestCtx, folderID, "")
	}()
	select {
	case err := <-done:
		return nil, err
	case <-time.After(scanAnswerWait):
		return done, nil
	}
}
