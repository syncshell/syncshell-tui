// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"encoding/json"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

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

type eventsMsg struct {
	generation int64
	events     []syncthing.Event
	cursor     int64
	gap        bool
	waiting    map[string]int // folder errors that only wait for a device
	err        error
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
			gap: len(events) == eventLimit, waiting: countWaiting(ctx, client, events),
		}
	}
}

// countWaiting reads what the summaries leave out, before they are shown: else
// a folder that only waits for a device would be red for a moment.
func countWaiting(ctx context.Context, client Client, events []syncthing.Event) map[string]int {
	latest := map[string]syncthing.FolderStatus{}
	for _, event := range events {
		if data, ok := folderSummary(event); ok {
			latest[data.Folder] = data.Summary
		}
	}
	waiting := map[string]int{}
	for id, status := range latest {
		if count := syncthing.CountWaiting(ctx, client, id, status); count > 0 {
			waiting[id] = count
		}
	}
	return waiting
}

type folderSummaryData struct {
	Folder  string                 `json:"folder"`
	Summary syncthing.FolderStatus `json:"summary"`
}

func folderSummary(event syncthing.Event) (data folderSummaryData, ok bool) {
	return data, event.Type == "FolderSummary" && json.Unmarshal(event.Data, &data) == nil
}

func (m Model) updateEvents(msg eventsMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation {
		return m, nil
	}
	m.polling = false
	if msg.err != nil {
		m.link = linkDown
		m.linkErr = msg.err
		return m.scheduleReconcile(retryInterval)
	}
	cursor := msg.cursor
	if cursor < m.snapshot.Cursor {
		return m.startHydration()
	}
	m.snapshot.Cursor = cursor
	reload := m.applyEvents(msg.events)
	for id, count := range msg.waiting {
		if status, known := m.snapshot.FolderStatus[id]; known {
			status.Waiting = count
			m.snapshot.FolderStatus[id] = status
		}
	}
	m.polling = true
	poll := pollEventsCmd(m.ctx, m.client, m.generation, cursor)
	var refresh tea.Cmd
	switch {
	case msg.gap:
		m.downloadProgress = make(map[string]map[string]transferProgress)
		m.progressDue = true
		m.feedback = footerNote{text: "Event gap detected; rebuilding current state", role: roleWarning}
		m, refresh = m.startHydration()
	case reload:
		m, refresh = m.refreshSoon()
	}
	return m, tea.Batch(poll, refresh)
}

type transferProgress struct {
	BytesTotal int64 `json:"bytesTotal"`
	BytesDone  int64 `json:"bytesDone"`
}

// applyEvents patches the snapshot from event payloads that carry complete
// state and reports whether any other event needs a full reload.
func (m *Model) applyEvents(events []syncthing.Event) (reload bool) {
	for _, event := range events {
		switch event.Type {
		case "ConfigSaved":
			var config syncthing.Config
			if json.Unmarshal(event.Data, &config) == nil {
				m.applyConfig(config)
			}
			reload = true // for new items and what depends on the settings
		case "DownloadProgress":
			var progress map[string]map[string]transferProgress
			if json.Unmarshal(event.Data, &progress) == nil {
				m.downloadProgress = progress
			}
		case "FolderSummary":
			data, ok := folderSummary(event)
			if !ok || m.snapshot.FolderStatus == nil {
				reload = true
				continue
			}
			m.snapshot.FolderStatus[data.Folder] = data.Summary
		case "FolderCompletion":
			var data struct {
				Folder string `json:"folder"`
				Device string `json:"device"`
				syncthing.Completion
			}
			if json.Unmarshal(event.Data, &data) != nil || m.snapshot.Completion == nil {
				continue // nothing is read yet, or by an answer that comes
			}
			if m.snapshot.Completion[data.Device] == nil {
				m.snapshot.Completion[data.Device] = make(map[string]syncthing.Completion)
			}
			m.snapshot.Completion[data.Device][data.Folder] = data.Completion
		case "StateChanged":
			var data struct {
				Folder string `json:"folder"`
				To     string `json:"to"`
			}
			if json.Unmarshal(event.Data, &data) != nil {
				reload = true
				continue
			}
			if status, known := m.snapshot.FolderStatus[data.Folder]; known {
				status.State = data.To
				m.snapshot.FolderStatus[data.Folder] = status
			}
		default:
			reload = true
		}
	}
	return reload
}

// applyConfig shows changed settings of known folders and devices at once; the
// reload that follows can take two seconds. New ones wait for it, as their
// state is not known yet.
func (m *Model) applyConfig(config syncthing.Config) {
	if len(config.Devices) == 0 {
		return // not a whole configuration, which always has the own device
	}
	m.snapshot.Config.Folders = updatedItems(m.snapshot.Config.Folders, config.Folders, folderIdentity)
	m.snapshot.Config.Devices = updatedItems(m.snapshot.Config.Devices, config.Devices, deviceIdentity)
	m.keepSelections()
}

func updatedItems[T any](known, saved []T, identity func(T) string) []T {
	byID := make(map[string]T, len(saved))
	for _, item := range saved {
		byID[identity(item)] = item
	}
	updated := make([]T, 0, len(known))
	for _, item := range known {
		if current, exists := byID[identity(item)]; exists {
			updated = append(updated, current)
		}
	}
	return updated
}
