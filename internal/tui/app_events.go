// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type transferProgress struct {
	BytesTotal          int64 `json:"bytesTotal"`
	BytesDone           int64 `json:"bytesDone"`
	Reused              int64 `json:"reused"`
	CopiedFromOrigin    int64 `json:"copiedFromOrigin"`
	CopiedFromElsewhere int64 `json:"copiedFromElsewhere"`
	Pulled              int64 `json:"pulled"`
	Pulling             int64 `json:"pulling"`
	Total               int64 `json:"total"`
}

// applyEvents patches the snapshot from event payloads that carry complete
// state and reports whether any other event needs a full reload.
func (m *Model) applyEvents(events []syncthing.Event) (reload bool) {
	for _, event := range events {
		switch event.Type {
		case "DownloadProgress":
			var progress map[string]map[string]transferProgress
			if json.Unmarshal(event.Data, &progress) == nil {
				m.downloadProgress = progress
			}
		case "FolderSummary":
			var data struct {
				Folder  string                 `json:"folder"`
				Summary syncthing.FolderStatus `json:"summary"`
			}
			if json.Unmarshal(event.Data, &data) != nil || m.snapshot.FolderStatus == nil {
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
				reload = true
				continue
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
