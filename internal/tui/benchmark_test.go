// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"fmt"
	"testing"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

func BenchmarkOverviewViewManyFolders(b *testing.B) {
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
	model.width = 120
	model.height = 40
	model.snapshot.FolderStatus = make(map[string]syncthing.FolderStatus, 1000)
	for index := range 1000 {
		id := fmt.Sprintf("folder-%04d", index)
		model.snapshot.Config.Folders = append(model.snapshot.Config.Folders,
			syncthing.Folder{ID: id, Label: id})
		model.snapshot.FolderStatus[id] = syncthing.FolderStatus{State: "idle"}
	}
	model.folderID = "folder-0999"
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = model.View()
	}
}
