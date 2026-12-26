// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// orderClient records which resources are written, in order.
type orderClient struct {
	*fakeClient
	order []string
}

func (c *orderClient) ReplaceResource(ctx context.Context, kind syncthing.ResourceKind, id string, document json.RawMessage) error {
	c.order = append(c.order, string(kind)+"/"+id)
	return c.fakeClient.ReplaceResource(ctx, kind, id, document)
}

// Making a device untrusted and giving its folder a password in one save wrote
// the device first; Syncthing then dropped the folder, which had no password yet.
func TestEditedDeviceWritesSharingBeforeItself(t *testing.T) {
	t.Parallel()
	client := &orderClient{fakeClient: deviceSharingClient()}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceDevice, "REMOTE")
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	share := findFolderMembership(t, model.editor().form, "docs")
	share.boolValue, share.changed = true, true
	share.input.SetValue("secret")
	setFormField(t, model.editor().form, "untrusted", "true")
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("not saveable: %v", model.editor().err)
	}
	if result := command().(editorSavedMsg); result.err != nil {
		t.Fatal(result.err)
	}
	if want := []string{"folder/docs", "device/REMOTE"}; !slices.Equal(client.order, want) {
		t.Fatalf("writes in order %q, want %q", client.order, want)
	}
}

// flakyShareClient adds devices, and fails the first folder write.
type flakyShareClient struct {
	*fakeClient
	adds, replaces []string
	failed         bool
}

func (c *flakyShareClient) Resource(ctx context.Context, kind syncthing.ResourceKind, id string) (json.RawMessage, error) {
	if kind == syncthing.ResourceDevice {
		return nil, &syncthing.Error{Status: http.StatusNotFound} // the device is new
	}
	return c.fakeClient.Resource(ctx, kind, id)
}

func (c *flakyShareClient) AddResource(_ context.Context, kind syncthing.ResourceKind, document json.RawMessage) error {
	c.adds = append(c.adds, string(kind)+" "+string(document))
	return nil
}

func (c *flakyShareClient) ReplaceResource(ctx context.Context, kind syncthing.ResourceKind, id string, document json.RawMessage) error {
	if kind == syncthing.ResourceFolder && !c.failed {
		c.failed = true
		return errors.New("HTTP 500")
	}
	c.replaces = append(c.replaces, string(kind)+"/"+id)
	return c.fakeClient.ReplaceResource(ctx, kind, id, document)
}

func (c *flakyShareClient) DefaultResource(context.Context, syncthing.ResourceKind) (json.RawMessage, error) {
	return json.RawMessage(`{"deviceID":"","name":"","addresses":["dynamic"]}`), nil
}

// A save that lands partly says what landed, closes and reloads; the user
// goes on from what Syncthing has then.
func TestHalfSavedDeviceAddSaysWhatLandedAndReloads(t *testing.T) {
	t.Parallel()
	client := &flakyShareClient{fakeClient: deviceSharingClient()}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openNewResourceEditor(syncthing.ResourceDevice, nil)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, model.editor().form, "deviceID", "NEWDEV")
	share := findFolderMembership(t, model.editor().form, "docs")
	share.boolValue, share.changed = true, true
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("not saveable: %v", model.editor().err)
	}
	model, _ = model.updateEditorSaved(command().(editorSavedMsg))
	if model.editor() != nil || model.err == nil || !strings.Contains(model.err.Error(), "device added, but sharing was not updated") ||
		!model.loading || len(client.adds) != 1 {
		t.Fatalf("after a partial save: editor %v, err %v, reloading %v, adds %q", model.editor() != nil, model.err, model.loading, client.adds)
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
	model, command := model.openResourceEditor(syncthing.ResourceDevice, "REMOTE")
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

func TestDeviceSharingWritesOneCompleteConfig(t *testing.T) {
	t.Parallel()
	baseline := json.RawMessage(`{
		"future":"keep",
		"devices":[{"deviceID":"REMOTE","name":"Old"}],
		"folders":[
			{"id":"alpha","devices":[{"deviceID":"REMOTE","encryptionPassword":"secret"}]},
			{"id":"beta","devices":[]}
		]
	}`)
	maskedConfig, err := transformSecrets(baseline, nil)
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(maskedConfig, &config); err != nil {
		t.Fatal(err)
	}
	device := json.RawMessage(`{"deviceID":"REMOTE","name":"Old"}`)
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceDevice,
	}, device, formContext{config: config})
	if err != nil {
		t.Fatal(err)
	}
	alpha := findFolderMembership(t, form, "alpha")
	alpha.boolValue = false
	alpha.changed = true
	beta := findFolderMembership(t, form, "beta")
	beta.boolValue = true
	beta.input.SetValue("new-secret")
	beta.changed = true
	name := findFormField(t, form, "name")
	name.input.SetValue("New")
	name.changed = true
	maskedDevice, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	document, err := form.deviceConfigDocument(baseline, maskedDevice, "REMOTE")
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(document, &decoded); err != nil {
		t.Fatal(err)
	}
	folders := anySlice(decoded["folders"])
	alphaFolder, _ := folders[0].(map[string]any)
	betaFolder, _ := folders[1].(map[string]any)
	devices := anySlice(decoded["devices"])
	updatedDevice, _ := devices[0].(map[string]any)
	betaPassword := memberEntry(betaFolder, "REMOTE")["encryptionPassword"]
	if decoded["future"] != "keep" || updatedDevice["name"] != "New" ||
		len(anySlice(alphaFolder["devices"])) != 0 || betaPassword != "new-secret" {
		t.Fatalf("configuration = %s", document)
	}
}

func TestFolderSharingPreservesSecretsByDeviceIdentity(t *testing.T) {
	t.Parallel()
	baseline := json.RawMessage(`{
		"id":"folder","path":"/data","devices":[
			{"deviceID":"LOCAL"},
			{"deviceID":"FIRST","encryptionPassword":"first-secret"},
			{"deviceID":"SECOND","encryptionPassword":"second-secret"}
		]
	}`)
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, baseline, formContext{
		myID: "LOCAL",
		devices: []syncthing.Device{
			{DeviceID: "LOCAL"}, {DeviceID: "FIRST"}, {DeviceID: "SECOND"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	first := findFormField(t, form, "devices")
	first.boolValue = false
	first.changed = true
	masked, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := restoreSecrets(masked, baseline)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Devices []syncthing.FolderDevice `json:"devices"`
	}
	if err := json.Unmarshal(restored, &decoded); err != nil {
		t.Fatal(err)
	}
	if hasMember(decoded.Devices, "FIRST") || !hasMember(decoded.Devices, "SECOND") {
		t.Fatalf("members = %#v", decoded.Devices)
	}
	for _, member := range decoded.Devices {
		if member.DeviceID == "SECOND" && member.EncryptionPassword != "second-secret" {
			t.Fatalf("second member = %#v", member)
		}
	}
}

func TestSharedDeviceWithoutPasswordStaysClean(t *testing.T) {
	t.Parallel()
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, json.RawMessage(`{"id":"folder","path":"/data","devices":[
		{"deviceID":"LOCAL"},{"deviceID":"REMOTE"}
	]}`), formContext{
		myID:    "LOCAL",
		devices: []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	member := findFormField(t, form, "devices")
	if member.input.Value() != "" || member.displayValue() != "[x]" || form.dirty() {
		t.Fatalf("password = %q, display = %q, dirty = %t",
			member.input.Value(), member.displayValue(), form.dirty())
	}
	document, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(document), "nil") {
		t.Fatalf("missing password became text: %s", document)
	}
}
