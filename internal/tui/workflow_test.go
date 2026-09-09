// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	conflictdomain "github.com/omarchy-QOL/syncshell-tui/internal/conflicts"
	"github.com/omarchy-QOL/syncshell-tui/internal/localfiles"
	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

func TestOfferedFolderEditorPreservesOfferIdentityAndSharing(t *testing.T) {
	t.Parallel()
	client := &recordingClient{fakeClient: &fakeClient{}}
	model := New(context.Background(), client)
	model.loading = false
	model.snapshot = syncthing.Snapshot{
		System: syncthing.SystemStatus{MyID: "LOCAL"},
		Config: syncthing.Config{Devices: []syncthing.Device{
			{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"},
		}},
		PendingFolders: map[string]syncthing.PendingFolder{
			"offered-id": {OfferedBy: map[string]syncthing.FolderOffer{
				"REMOTE": {Label: "Offered folder"},
			}},
		},
	}
	model.noticeID = "folder-offered-id-REMOTE"
	model, command, handled := model.dispatchNoticeAction("notice-add")
	if !handled || command == nil {
		t.Fatal("offered folder did not open an editor")
	}
	loaded := command().(editorLoadedMsg)
	model, _ = model.updateEditorLoaded(loaded)
	document, err := restoreSecrets([]byte(model.editor.area.Value()), model.editor.baseline)
	if err != nil {
		t.Fatal(err)
	}
	var folder map[string]any
	if err := json.Unmarshal(document, &folder); err != nil {
		t.Fatal(err)
	}
	folder["path"] = "/data/offered"
	document, _ = json.Marshal(folder)
	display, _ := displayJSON(document)
	model.editor.area.SetValue(display)
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("offered folder was not saveable: %v", model.editor.err)
	}
	saved := command().(editorSavedMsg)
	if saved.err != nil {
		t.Fatal(saved.err)
	}
	var added struct {
		ID      string                   `json:"id"`
		Devices []syncthing.FolderDevice `json:"devices"`
	}
	if err := json.Unmarshal(client.added, &added); err != nil {
		t.Fatal(err)
	}
	if added.ID != "offered-id" || !hasMember(added.Devices, "LOCAL") ||
		!hasMember(added.Devices, "REMOTE") {
		t.Fatalf("added folder = %#v", added)
	}
}

func TestVersionRestoreKeepsOnlyPartialFailuresSelected(t *testing.T) {
	t.Parallel()
	client := &versionFailureClient{
		fakeClient: &fakeClient{},
		failures:   syncthing.RestoreFailures{"failed.txt": "permission denied"},
	}
	model := New(context.Background(), client)
	model.loading = false
	model.versions = &versionsState{
		folderID: "folder",
		selection: syncthing.RestoreSelection{
			"ok.txt": time.Unix(10, 0), "failed.txt": time.Unix(20, 0),
		},
		requestID: 1,
	}
	model.beginViewContext()
	model, command := model.restoreSelectedVersions()
	message := command().(versionsRestoredMsg)
	model, _ = model.updateVersionsRestored(message)
	if model.versions == nil || len(model.versions.selection) != 1 {
		t.Fatalf("partial restore state = %#v", model.versions)
	}
	if _, ok := model.versions.selection["failed.txt"]; !ok {
		t.Fatal("failed version was not retained for review")
	}
}

func TestResourceEditorPreservesUnknownFields(t *testing.T) {
	t.Parallel()
	client := &replaceRecordingClient{fakeClient: &fakeClient{
		resource: json.RawMessage(
			`{"id":"folder","path":"/data","label":"Old","future":{"enabled":true}}`),
	}}
	model := New(context.Background(), client)
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceFolder, "folder", false)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	document, err := restoreSecrets([]byte(model.editor.area.Value()), model.editor.baseline)
	if err != nil {
		t.Fatal(err)
	}
	var folder map[string]any
	_ = json.Unmarshal(document, &folder)
	folder["label"] = "New"
	document, _ = json.Marshal(folder)
	display, _ := displayJSON(document)
	model.editor.area.SetValue(display)
	model, command = model.saveEditor()
	result := command().(editorSavedMsg)
	if result.err != nil {
		t.Fatal(result.err)
	}
	var replaced map[string]any
	if err := json.Unmarshal(client.replaced, &replaced); err != nil {
		t.Fatal(err)
	}
	future, _ := replaced["future"].(map[string]any)
	if replaced["label"] != "New" || future["enabled"] != true {
		t.Fatalf("replaced resource = %#v", replaced)
	}
}

func TestEventGapHydrationConvergesWithoutRedirectingSelection(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{})
	model.loading = false
	model.polling = true
	model.online = true
	model.folderID = "selected"
	model.snapshot = syncthing.Snapshot{
		Cursor: 10,
		Config: syncthing.Config{Folders: []syncthing.Folder{{ID: "selected"}}},
	}
	updated, _ := model.updateEvents(eventsMsg{
		generation: model.generation, cursor: 20, gap: true,
		events: []syncthing.Event{{ID: 20, Type: "ConfigSaved"}},
	})
	model = updated.(Model)
	if !model.loading || !model.stale {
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
	model = updated.(Model)
	if model.stale || model.folderID != "selected" {
		t.Fatalf("reconciled state = stale:%t selection:%q", model.stale, model.folderID)
	}
}

func TestNavigationRemainsResponsiveDuringFolderMutation(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client)
	model.loading = false
	model.online = true
	model.folderID = "folder"
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "folder"}}
	updated, command := model.pauseSelected()
	model = updated.(Model)
	if command == nil {
		t.Fatal("pause command did not start")
	}
	updated, _ = model.updateKey(keyPress('3'))
	model = updated.(Model)
	if model.activeTab != notificationsTab || model.operation == "" {
		t.Fatal("tab navigation blocked while mutation was in flight")
	}
	result := command().(operationMsg)
	updated, _ = model.updateOperation(result)
	model = updated.(Model)
	if model.activeTab != notificationsTab {
		t.Fatal("late mutation result redirected the active tab")
	}
}

func TestScanSuccessDoesNotClaimSynchronization(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client)
	model.loading = false
	model.online = true
	model.folderID = "folder"
	folder := syncthing.Folder{ID: "folder", Devices: []syncthing.FolderDevice{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"}}}
	model.snapshot.Config.Folders = []syncthing.Folder{folder}
	model.snapshot.FolderStatus = map[string]syncthing.FolderStatus{
		"folder": {State: "idle", NeedTotalItems: 3},
	}
	updated, command := model.scanSelected()
	model = updated.(Model)
	result := command().(operationMsg)
	updated, _ = model.updateOperation(result)
	model = updated.(Model)
	if folderState(folder, model.snapshot.FolderStatus["folder"]) != "Out of Sync (3)" {
		t.Fatal("successful scan was presented as successful synchronization")
	}
}

func TestConflictRestoreRequiresExactPathConfirmation(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{})
	model.host = localfiles.Capabilities{Restore: true}
	model.conflicts.groups = []conflictdomain.Group{{
		ID: "group", FolderID: "folder", Root: "/data", Path: "notes.txt",
		Copies: []conflictdomain.File{{
			Path: "notes.sync-conflict-copy.txt", Available: true,
		}},
	}}
	model.conflicts.selected = "group"
	model, command := model.dispatchAction("restore-conflict-0")
	if command != nil || model.confirm == nil ||
		!strings.Contains(model.confirm.detail, "/data/notes.txt") {
		t.Fatalf("restore confirmation = %#v", model.confirm)
	}
}

type recordingClient struct {
	*fakeClient
	added json.RawMessage
}

func (c *recordingClient) DefaultResource(
	context.Context,
	syncthing.ResourceKind,
) (json.RawMessage, error) {
	return json.RawMessage(`{"id":"","path":"","devices":[]}`), nil
}

func (c *recordingClient) AddResource(
	_ context.Context,
	_ syncthing.ResourceKind,
	document json.RawMessage,
) error {
	c.added = append(c.added[:0], document...)
	return nil
}

type versionFailureClient struct {
	*fakeClient
	failures syncthing.RestoreFailures
}

type replaceRecordingClient struct {
	*fakeClient
	replaced json.RawMessage
}

func (c *replaceRecordingClient) ReplaceResource(
	_ context.Context,
	_ syncthing.ResourceKind,
	_ string,
	document json.RawMessage,
) error {
	c.replaced = append(c.replaced[:0], document...)
	return nil
}

func (c *versionFailureClient) RestoreVersions(
	context.Context,
	string,
	syncthing.RestoreSelection,
) (syncthing.RestoreFailures, error) {
	return c.failures, nil
}

func hasMember(devices []syncthing.FolderDevice, deviceID string) bool {
	for _, device := range devices {
		if device.DeviceID == deviceID {
			return true
		}
	}
	return false
}
