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
	model := New(context.Background(), client, Options{})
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
	setFormField(t, model.editor.form, "path", "/data/offered")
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
	model := New(context.Background(), client, Options{})
	model.loading = false
	model.surface = surfaceVersions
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
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceFolder, "folder", false)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, model.editor.form, "label", "New")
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

func TestSettingsEditorSavesTypedFullConfiguration(t *testing.T) {
	t.Parallel()
	client := &fakeClient{configDocument: json.RawMessage(`{
		"future":{"enabled":true},
		"folders":[],
		"devices":[{"deviceID":"LOCAL","name":"Old"}],
		"options":{"minHomeDiskFree":{"value":1,"unit":"%"},"urAccepted":-1},
		"gui":{"address":"127.0.0.1:8384","apiKey":"secret"}
	}`)}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model.snapshot.System.MyID = "LOCAL"
	model, command := model.openSettingsEditor("General")
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, model.editor.form, "devices.0.name", "Local")
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("settings were not saveable: %v", model.editor.err)
	}
	result := command().(editorSavedMsg)
	if result.err != nil || result.stale {
		t.Fatalf("save result = %#v", result)
	}
	client.mu.Lock()
	written := append(json.RawMessage(nil), client.replacedConfig...)
	client.mu.Unlock()
	if !strings.Contains(string(written), `"name":"Local"`) ||
		!strings.Contains(string(written), `"apiKey":"secret"`) ||
		!strings.Contains(string(written), `"future":{"enabled":true}`) {
		t.Fatalf("saved settings = %s", written)
	}
}

func TestDeviceEditorSavesSharingWithDevice(t *testing.T) {
	t.Parallel()
	client := &fakeClient{
		resource: json.RawMessage(`{"deviceID":"REMOTE","name":"Remote"}`),
		configDocument: json.RawMessage(`{
			"folders":[{"id":"docs","label":"Documents","devices":[]}],
			"devices":[{"deviceID":"REMOTE","name":"Remote"}],
			"options":{},"gui":{"address":"127.0.0.1:8384"}
		}`),
	}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceDevice, "REMOTE", false)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	share := findFolderMembership(t, model.editor.form, "docs")
	share.boolValue = true
	share.changed = true
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("device was not saveable: %v", model.editor.err)
	}
	result := command().(editorSavedMsg)
	if result.err != nil || result.stale {
		t.Fatalf("save result = %#v", result)
	}
	client.mu.Lock()
	written := append(json.RawMessage(nil), client.replacedConfig...)
	client.mu.Unlock()
	if !strings.Contains(string(written), `"id":"docs"`) ||
		!strings.Contains(string(written), `"deviceID":"REMOTE"`) {
		t.Fatalf("saved config = %s", written)
	}
}

func TestEventGapHydrationConvergesWithoutRedirectingSelection(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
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
	model := New(context.Background(), client, Options{})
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
	model := New(context.Background(), client, Options{})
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
	model := New(context.Background(), &fakeClient{}, Options{})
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

func setFormField(t *testing.T, form *formState, path, value string) {
	t.Helper()
	if form == nil {
		t.Fatal("editor form is unavailable")
	}
	for _, tab := range form.tabs {
		for _, field := range tab.fields {
			if field.spec.path == path {
				field.input.SetValue(value)
				field.changed = true
				return
			}
		}
	}
	t.Fatalf("form field %q not found", path)
}
