// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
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

func (m *Model) applyEvents(events []syncthing.Event) {
	for _, event := range events {
		if event.Type != "DownloadProgress" {
			continue
		}
		var progress map[string]map[string]transferProgress
		if json.Unmarshal(event.Data, &progress) == nil {
			m.downloadProgress = progress
		}
	}
}
