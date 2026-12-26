// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestEventCommandDetectsFullPageAsGap(t *testing.T) {
	t.Parallel()
	full := make([]syncthing.Event, eventLimit)
	for index := range full {
		full[index].ID = int64(11 + index)
	}
	client := &fakeClient{events: full}
	message := pollEventsCmd(context.Background(), client, 1, 10)().(eventsMsg)
	if !message.gap || message.cursor != full[len(full)-1].ID {
		t.Fatalf("full page gap = %v, cursor = %d", message.gap, message.cursor)
	}
	if !slices.Equal(client.eventTypes, eventTypes) {
		t.Fatalf("event filter = %v", client.eventTypes)
	}
	client.events = []syncthing.Event{{ID: 500}}
	message = pollEventsCmd(context.Background(), client, 1, 10)().(eventsMsg)
	if message.gap {
		t.Fatal("skipped filtered event IDs were treated as a gap")
	}
}

func TestPayloadEventsPatchSnapshotWithoutReload(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {State: "idle"}}
	model.snapshot.Completion = map[string]map[string]syncthing.Completion{}
	reload := model.applyEvents([]syncthing.Event{
		{Type: "StateChanged", Data: json.RawMessage(`{"folder":"docs","to":"syncing"}`)},
		{Type: "FolderCompletion", Data: json.RawMessage(
			`{"folder":"docs","device":"REMOTE","completion":42,"needBytes":7}`)},
		{Type: "FolderSummary", Data: json.RawMessage(
			`{"folder":"music","summary":{"state":"scanning"}}`)},
	})
	completion := model.snapshot.Completion["REMOTE"]["docs"]
	if reload || model.snapshot.FolderStatus["docs"].State != "syncing" ||
		model.snapshot.FolderStatus["music"].State != "scanning" ||
		completion.Completion != 42 || completion.NeedBytes != 7 {
		t.Fatalf("reload = %v, snapshot = %#v", reload, model.snapshot)
	}
	if !model.applyEvents([]syncthing.Event{{Type: "ConfigSaved"}}) {
		t.Fatal("config change did not request a reload")
	}
}

func TestDownloadProgressEventUpdatesCurrentTransfer(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.applyEvents([]syncthing.Event{{
		Type: "DownloadProgress",
		Data: json.RawMessage(`{"folder":{"path":{"bytesDone":25,"bytesTotal":100}}}`),
	}})
	progress := model.downloadProgress["folder"]["path"]
	if progress.BytesDone != 25 || progress.BytesTotal != 100 {
		t.Fatalf("progress = %#v", progress)
	}
}

func TestEventReloadWaitsForRefreshInterval(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.updatedAt = time.Now()
	reconcile := model.reconcileID
	updated, _ := model.updateEvents(eventsMsg{
		generation: model.generation,
		events:     []syncthing.Event{{ID: 1, Type: "ConfigSaved"}},
		cursor:     1,
	})
	if updated.loading || updated.reconcileID == reconcile {
		t.Fatalf("loading = %v, reconcile scheduled = %v",
			updated.loading, updated.reconcileID != reconcile)
	}
	updated.updatedAt = time.Now().Add(-eventRefreshInterval)
	updated, _ = updated.updateEvents(eventsMsg{
		generation: updated.generation,
		events:     []syncthing.Event{{ID: 2, Type: "ConfigSaved"}},
		cursor:     2,
	})
	if !updated.loading {
		t.Fatal("reload did not start after the refresh interval")
	}
}

func TestEventGapHydrationConvergesWithoutRedirectingSelection(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.polling = true
	model.link = linkOnline
	model.folderID = "selected"
	model.snapshot = syncthing.Snapshot{
		Cursor: 10,
		Config: syncthing.Config{Folders: []syncthing.Folder{{ID: "selected"}}},
	}
	updated, _ := model.updateEvents(eventsMsg{
		generation: model.generation, cursor: 20, gap: true,
		events: []syncthing.Event{{ID: 20, Type: "ConfigSaved"}},
	})
	model = updated
	if !model.loading {
		t.Fatal("event gap did not start authoritative hydration")
	}
	updated, _ = model.updateHydration(hydrationMsg{
		generation: model.generation,
		id:         model.hydrationID,
		snapshot: syncthing.Snapshot{
			Cursor: 20,
			Config: syncthing.Config{Folders: []syncthing.Folder{
				{ID: "new"}, {ID: "selected", Label: "Updated"},
			}},
		},
	})
	model = updated
	if model.link != linkOnline || model.folderID != "selected" {
		t.Fatalf("reconciled state = link:%d selection:%q", model.link, model.folderID)
	}
}
