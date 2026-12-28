// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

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
		{Type: "DownloadProgress", Data: json.RawMessage(
			`{"docs":{"a.txt":{"bytesDone":25,"bytesTotal":100}}}`)},
	})
	completion := model.snapshot.Completion["REMOTE"]["docs"]
	if reload || model.snapshot.FolderStatus["docs"].State != "syncing" ||
		model.snapshot.FolderStatus["music"].State != "scanning" ||
		completion.Completion != 42 || completion.NeedBytes != 7 ||
		model.downloadProgress["docs"]["a.txt"] != (transferProgress{BytesTotal: 100, BytesDone: 25}) {
		t.Fatalf("reload = %v, snapshot = %#v", reload, model.snapshot)
	}
	if !model.applyEvents([]syncthing.Event{{Type: "ConfigSaved"}}) {
		t.Fatal("config change did not request a reload")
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

// A folder type changed elsewhere showed up to two seconds late, and the menu
// offered what belonged to the old type.
func TestSavedConfigurationShowsAtOnce(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.folderID = "gone"
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Type: "sendreceive"}, {ID: "gone"}}
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE", Name: "old"}}
	before := m
	saved := `{"folders":[{"id":"new"},{"id":"docs","type":"receiveonly"}],"devices":[{"deviceID":"REMOTE","name":"laptop"},{"deviceID":"LOCAL"}]}`
	if !m.applyEvents([]syncthing.Event{{Type: "ConfigSaved", Data: json.RawMessage(saved)}}) {
		t.Error("no reload after the configuration was saved")
	}
	folders, devices := m.snapshot.Config.Folders, m.snapshot.Config.Devices
	if len(folders) != 1 || folders[0].ID != "docs" || folders[0].Type != "receiveonly" || m.folderID != "docs" {
		t.Errorf("folders %+v, selected %q", folders, m.folderID)
	}
	if len(devices) != 2 || devices[1].Name != "laptop" {
		t.Errorf("devices %+v", devices)
	}
	if before.snapshot.Config.Folders[0].Type != "sendreceive" {
		t.Error("the list of an older model changed")
	}
	for _, data := range []string{"", "{}", "null", `{"version":37}`} {
		if m.applyEvents([]syncthing.Event{{Type: "ConfigSaved", Data: json.RawMessage(data)}}); len(m.snapshot.Config.Folders) != 1 {
			t.Fatalf("an event with %q emptied the list", data)
		}
	}
}

// reloadComes runs the commands and returns after how long one of them starts a
// reload that m still wants; the time is simulated.
func reloadComes(m Model, commands ...tea.Cmd) time.Duration {
	start := time.Now()
	arrived := make(chan tea.Msg, 20)
	var run func(tea.Cmd)
	run = func(command tea.Cmd) {
		if command == nil {
			return
		}
		message := command()
		if batch, ok := message.(tea.BatchMsg); ok {
			for _, one := range batch {
				go run(one)
			}
			return
		}
		arrived <- message
	}
	for _, command := range commands {
		go run(command)
	}
	for message := range arrived {
		if reload, ok := message.(reconcileMsg); ok && reload.id == m.reconcileID {
			break
		}
	}
	return time.Since(start)
}

// A change that Syncthing reported while a reload ran was planned to be read
// two seconds later, but the end of that reload put its own half minute there.
func TestChangeDuringAReloadIsReadSoon(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := slotModel()
		m.polling, m.hostCheckStarted = true, true
		m, _ = m.startHydration()
		m, planned := m.updateEvents(eventsMsg{generation: m.generation, cursor: 1,
			events: []syncthing.Event{{ID: 1, Type: "PendingFoldersChanged"}}})
		m, after := m.updateHydration(hydrationMsg{generation: m.generation, id: m.hydrationID, snapshot: m.snapshot})
		if delay := reloadComes(m, planned, after); delay > eventRefreshInterval {
			t.Errorf("the change is read after %v, want %v", delay, eventRefreshInterval)
		}
		// Once it was read, the routine interval is enough again.
		m, _ = m.startHydration()
		m, after = m.updateHydration(hydrationMsg{generation: m.generation, id: m.hydrationID, snapshot: m.snapshot})
		if delay := reloadComes(m, after); delay != reconcileInterval {
			t.Errorf("then the next reload comes after %v, want %v", delay, reconcileInterval)
		}
	})
}

// A summary has only the number of errors. That a switched off computer is the
// reason stands in their texts, which are read before the folder is shown.
func TestSummaryTellsWaitingFromFailed(t *testing.T) {
	t.Parallel()
	const gone = "syncing: no connected device has the required version of this file"
	summary := syncthing.Event{ID: 5, Type: "FolderSummary", Data: json.RawMessage(
		`{"folder":"docs","summary":{"state":"idle","errors":2,"pullErrors":2,"needTotalItems":2}}`)}
	for want, texts := range map[string][2]string{
		"Waiting for a Device": {gone, "syncing: finishing: pull: connection closed"},
		"Failed Items":         {gone, "permission denied"},
	} {
		client := &fakeClient{failed: []syncthing.FileItem{{Path: "a", Error: texts[0]}, {Path: "b", Error: texts[1]}}}
		m := clientModel(client)
		m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}}
		m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {State: "idle"}}
		events := []syncthing.Event{summary}
		m, _ = m.updateEvents(eventsMsg{generation: m.generation, cursor: 5, events: events, waiting: countWaiting(m.ctx, client, events)})
		if got := m.folderStatus(m.snapshot.Config.Folders[0]).label; got != want {
			t.Errorf("%q: %q, want %q", texts, got, want)
		}
	}
}
