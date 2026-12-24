// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/localfiles"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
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
	model, command := model.dispatchNoticeAction(actionNoticeAddFolder)
	if command == nil {
		t.Fatal("offered folder did not open an editor")
	}
	loaded := command().(editorLoadedMsg)
	model, _ = model.updateEditorLoaded(loaded)
	setFormField(t, model.editor().form, "path", "/data/offered")
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("offered folder was not saveable: %v", model.editor().err)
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
	model.task = &versionsState{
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
	if model.versions() == nil || len(model.versions().selection) != 1 {
		t.Fatalf("partial restore state = %#v", model.versions())
	}
	if _, ok := model.versions().selection["failed.txt"]; !ok {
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
	setFormField(t, model.editor().form, "label", "New")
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
	setFormField(t, model.editor().form, "devices.0.name", "Local")
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("settings were not saveable: %v", model.editor().err)
	}
	result := command().(editorSavedMsg)
	if result.err != nil {
		t.Fatalf("save result = %#v", result)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	// Only the renamed field is written; the API key and unknown keys are not.
	if want := []string{`device/LOCAL {"name":"Local"}`}; !slices.Equal(client.patches, want) {
		t.Fatalf("settings patches = %q, want %q", client.patches, want)
	}
}

func TestDeviceEditorSavesSharingWithDevice(t *testing.T) {
	t.Parallel()
	client := deviceSharingClient()
	model := openDeviceSharing(t, client)
	result := saveDeviceSharing(t, model)
	if result.err != nil {
		t.Fatalf("save result = %#v", result)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	written := string(client.folderWrites["docs"])
	if len(client.patches) > 0 || !strings.Contains(written, `"deviceID":"REMOTE"`) {
		t.Fatalf("config patches = %q, folder docs = %s", client.patches, written)
	}
}

func TestDeviceSharingKeepsConcurrentFolderChanges(t *testing.T) {
	t.Parallel()
	client := deviceSharingClient()
	model := openDeviceSharing(t, client)
	client.mu.Lock()
	client.configDocument = json.RawMessage(`{
		"folders":[{"id":"docs","label":"Renamed","devices":[{"deviceID":"OTHER"}]}],
		"devices":[{"deviceID":"REMOTE","name":"Remote"}],
		"options":{"changed":true},"gui":{"address":"127.0.0.1:8384"}
	}`)
	client.mu.Unlock()
	result := saveDeviceSharing(t, model)
	if result.err != nil {
		t.Fatalf("save result = %#v", result)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	written := string(client.folderWrites["docs"])
	for _, want := range []string{`"label":"Renamed"`, `"deviceID":"OTHER"`, `"deviceID":"REMOTE"`} {
		if !strings.Contains(written, want) {
			t.Fatalf("folder docs = %s, missing %s", written, want)
		}
	}
}

func TestDeviceSharingRefusesChangedMembership(t *testing.T) {
	t.Parallel()
	client := deviceSharingClient()
	model := openDeviceSharing(t, client)
	client.mu.Lock()
	client.configDocument = json.RawMessage(`{
		"folders":[{"id":"docs","devices":[{"deviceID":"REMOTE","encryptionPassword":"x"}]}],
		"devices":[{"deviceID":"REMOTE","name":"Remote"}],
		"options":{},"gui":{"address":"127.0.0.1:8384"}
	}`)
	client.mu.Unlock()
	result := saveDeviceSharing(t, model)
	client.mu.Lock()
	defer client.mu.Unlock()
	if !errors.Is(result.err, errConfigChanged) || client.replacements != 0 {
		t.Fatalf("result = %v, replacements = %d", result.err, client.replacements)
	}
}

func deviceSharingClient() *fakeClient {
	return &fakeClient{
		resource: json.RawMessage(`{"deviceID":"REMOTE","name":"Remote"}`),
		configDocument: json.RawMessage(`{
			"folders":[{"id":"docs","label":"Documents","devices":[]}],
			"devices":[{"deviceID":"REMOTE","name":"Remote"}],
			"options":{},"gui":{"address":"127.0.0.1:8384"}
		}`),
	}
}

func openDeviceSharing(t *testing.T, client *fakeClient) Model {
	t.Helper()
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceDevice, "REMOTE", false)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	share := findFolderMembership(t, model.editor().form, "docs")
	share.boolValue = true
	share.changed = true
	return model
}

func saveDeviceSharing(t *testing.T, model Model) editorSavedMsg {
	t.Helper()
	model, command := model.saveEditor()
	if command == nil {
		t.Fatalf("device was not saveable: %v", model.editor().err)
	}
	return command().(editorSavedMsg)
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

func TestNavigationRemainsResponsiveDuringFolderMutation(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.updatedAt = time.Now()
	model.loading = false
	model.link = linkOnline
	model.folderID = "folder"
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "folder"}}
	updated, command := model.pauseSelected()
	model = updated
	if command == nil {
		t.Fatal("pause command did not start")
	}
	updated, _ = model.updateKey(keyPress('3'))
	model = updated
	if model.activeTab != notificationsTab || model.operation == "" {
		t.Fatal("tab navigation blocked while mutation was in flight")
	}
	result := command().(operationMsg)
	updated, _ = model.updateOperation(result)
	model = updated
	if model.activeTab != notificationsTab {
		t.Fatal("late mutation result redirected the active tab")
	}
}

func TestScanSuccessDoesNotClaimSynchronization(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model.link = linkOnline
	model.folderID = "folder"
	folder := syncthing.Folder{ID: "folder", Devices: []syncthing.FolderDevice{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"}}}
	model.snapshot.Config.Folders = []syncthing.Folder{folder}
	model.snapshot.FolderStatus = map[string]syncthing.FolderStatus{
		"folder": {State: "idle", NeedTotalItems: 3},
	}
	updated, command := model.scanSelected()
	model = updated
	result := command().(operationMsg)
	updated, _ = model.updateOperation(result)
	model = updated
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
	model, command := model.dispatchAction(actionEntry{
		kind: actionRestoreConflict, target: "notes.sync-conflict-copy.txt"})
	if command != nil || model.confirm() == nil ||
		!strings.Contains(model.confirm().detail, "/data/notes.txt") {
		t.Fatalf("restore confirmation = %#v", model.confirm())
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

// Versions holds the picked versions; a restore checks them first.
func (c *versionFailureClient) Versions(context.Context, string) (syncthing.Versions, error) {
	return syncthing.Versions{
		"ok.txt":     {{VersionTime: time.Unix(10, 0)}},
		"failed.txt": {{VersionTime: time.Unix(20, 0)}},
	}, nil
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

type folderAddOrderClient struct {
	*fakeClient
	calls []string
}

func (c *folderAddOrderClient) Section(context.Context, syncthing.ConfigSection) (json.RawMessage, error) {
	return json.RawMessage(`{"lines":[]}`), nil
}

func (c *folderAddOrderClient) AddResource(
	_ context.Context,
	_ syncthing.ResourceKind,
	document json.RawMessage,
) error {
	var folder struct {
		Paused bool `json:"paused"`
	}
	if err := json.Unmarshal(document, &folder); err != nil {
		return err
	}
	c.calls = append(c.calls, fmt.Sprintf("add paused=%t", folder.Paused))
	return nil
}

func (c *folderAddOrderClient) ReplaceIgnorePatterns(context.Context, string, []string) error {
	c.calls = append(c.calls, "ignores")
	return nil
}

func (c *folderAddOrderClient) SetFolderPaused(_ context.Context, _ string, paused bool) error {
	c.calls = append(c.calls, fmt.Sprintf("set paused=%t", paused))
	return nil
}

func TestNewFolderAppliesIgnoresBeforeItStarts(t *testing.T) {
	t.Parallel()
	for wanted, calls := range map[bool]string{
		false: "add paused=true, ignores, set paused=false",
		true:  "add paused=true, ignores",
	} {
		client := &folderAddOrderClient{fakeClient: &fakeClient{}}
		model := New(context.Background(), client, Options{})
		err := model.persistEditor(context.Background(), editorSave{
			editor:        editorState{add: true, resourceKind: syncthing.ResourceFolder},
			identity:      "new-folder",
			document:      json.RawMessage(fmt.Sprintf(`{"id":"new-folder","paused":%t}`, wanted)),
			patterns:      []string{"*.tmp"},
			ignoreChanged: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(client.calls, ", "); got != calls {
			t.Errorf("paused=%t calls = %q, want %q", wanted, got, calls)
		}
	}
}
