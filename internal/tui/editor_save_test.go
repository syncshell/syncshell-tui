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

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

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

type countingAddClient struct {
	*fakeClient
	added int
}

func (c *countingAddClient) AddResource(context.Context, syncthing.ResourceKind, json.RawMessage) error {
	c.added++
	return nil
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

func TestResourceEditorPreservesUnknownFields(t *testing.T) {
	t.Parallel()
	client := &replaceRecordingClient{fakeClient: &fakeClient{
		resource: json.RawMessage(
			`{"id":"folder","path":"/data","label":"Old","future":{"enabled":true}}`),
	}}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceFolder, "folder")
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

func TestEditorRefusesConcurrentExternalChange(t *testing.T) {
	t.Parallel()
	client := &fakeClient{resource: json.RawMessage(`{"id":"alpha","label":"Original","path":"/data"}`)}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, load := model.openResourceEditor(syncthing.ResourceFolder, "alpha")
	loaded := load().(editorLoadedMsg)
	model, _ = model.updateEditorLoaded(loaded)
	setFormField(t, model.editor().form, "label", "Mine")
	client.mu.Lock()
	client.resource = json.RawMessage(`{"id":"alpha","label":"External","path":"/data"}`)
	client.mu.Unlock()
	model, save := model.saveEditor()
	saved := save().(editorSavedMsg)
	if !errors.Is(saved.err, errConfigChanged) {
		t.Fatalf("save result = %#v", saved)
	}
	model, _ = model.updateEditorSaved(saved)
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.replacements != 0 || model.editor().err == nil {
		t.Fatal("stale draft replaced external configuration")
	}
}

// B-14: a device added elsewhere while the add form was open was replaced
// by the form's defaults; Syncthing's add overwrites one of the same ID.
func TestAddDoesNotReplaceOneAddedMeanwhile(t *testing.T) {
	t.Parallel()
	client := &countingAddClient{fakeClient: &fakeClient{
		resource: json.RawMessage(`{"deviceID":"NEW-DESKTOP","name":"added-outside","maxSendKbps":5}`)}}
	m := New(context.Background(), client, Options{})
	save := editorSave{identity: "NEW-DESKTOP", document: json.RawMessage(`{"deviceID":"NEW-DESKTOP","name":"new-desktop"}`),
		editor: editorState{add: true, resourceKind: syncthing.ResourceDevice}}
	if err := m.writeEditorDocument(context.Background(), save); err == nil || client.added > 0 {
		t.Fatalf("err %v, adds %d", err, client.added)
	}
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

// defaultIgnoresClient offers "*.def" as the default ignore patterns.
type defaultIgnoresClient struct{ folderAddOrderClient }

func (c *defaultIgnoresClient) Section(context.Context, syncthing.ConfigSection) (json.RawMessage, error) {
	return json.RawMessage(`{"lines":["*.def"]}`), nil
}

// Default patterns that were left alone are not written: the directory may
// have a .stignore already, and Syncthing keeps no copy of it.
func TestNewFolderKeepsAnIgnoreFileItAlreadyHas(t *testing.T) {
	t.Parallel()
	client := &defaultIgnoresClient{folderAddOrderClient{fakeClient: &fakeClient{}}}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openNewResourceEditor(syncthing.ResourceFolder, nil)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, model.editor().form, "id", "defs")
	setFormField(t, model.editor().form, "path", "/data/defs")
	save, err := model.prepareEditorSave(*model.editor())
	if err != nil {
		t.Fatal(err)
	}
	if save.ignoreChanged {
		t.Fatalf("untouched default patterns %q would replace the directory's own", save.patterns)
	}
}

// looseIDClient reads device IDs like Syncthing, which takes any spelling and
// answers an empty ID for one that is wrong.
type looseIDClient struct{ flakyShareClient }

func (c *looseIDClient) ValidateDeviceID(_ context.Context, id string) (string, error) {
	if id = strings.ToUpper(strings.ReplaceAll(id, " ", "")); id != "NEWDEV" {
		return "", nil
	}
	return id, nil
}

// A device ID in another spelling was refused; it is saved in Syncthing's own
// form, in the device, in the shared folder and as the selection.
func TestDeviceIDIsSavedInSyncthingsForm(t *testing.T) {
	t.Parallel()
	for typed, valid := range map[string]bool{"new dev": true, "nonsense": false} {
		client := &looseIDClient{flakyShareClient{fakeClient: deviceSharingClient(), failed: true}}
		model := New(context.Background(), client, Options{})
		model.loading = false
		model, command := model.openNewResourceEditor(syncthing.ResourceDevice, nil)
		model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
		setFormField(t, model.editor().form, "deviceID", typed)
		share := findFolderMembership(t, model.editor().form, "docs")
		share.boolValue, share.changed = true, true
		model, command = model.saveEditor()
		saved := command().(editorSavedMsg)
		if !valid {
			if saved.err == nil || len(client.adds) != 0 {
				t.Errorf("%q: error %v, adds %q", typed, saved.err, client.adds)
			}
			continue
		}
		folder := string(client.folderWrites["docs"])
		if saved.err != nil || saved.identity != "NEWDEV" || len(client.adds) != 1 ||
			!strings.Contains(client.adds[0], `"deviceID":"NEWDEV"`) || !strings.Contains(folder, `"deviceID":"NEWDEV"`) {
			t.Errorf("%q: error %v, selected %q, adds %q, folder %s", typed, saved.err, saved.identity, client.adds, folder)
		}
	}
}

// O5: a save that ends the connection dropped a running pause's result, and
// its spinner, now also the write slot, stayed for good.
func TestConnectionSaveFreesTheSlotOfAWriteItOrphans(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	oldGeneration := m.generation
	m.task = &editorState{requestID: 1, saving: true}
	m = sendAll(m, editorSavedMsg{generation: m.generation, requestID: 1, reconnect: true})
	m = sendAll(m, operationMsg{generation: oldGeneration, name: pausing, success: "Folder paused"})
	if m.operation != "" {
		t.Fatalf("spinner %q stays with no write running", m.operation)
	}
}
