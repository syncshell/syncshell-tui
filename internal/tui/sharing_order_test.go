// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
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
	model, command := model.openResourceEditor(syncthing.ResourceDevice, "REMOTE", false)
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

// A retry after a half-failed sharing save was refused as an external change,
// although the folder held the entry this save itself had written.
func TestSharingRetryAcceptsItsOwnLandedEntry(t *testing.T) {
	t.Parallel()
	client := deviceSharingClient()
	model := openDeviceSharing(t, client)
	save, err := model.prepareEditorSave(*model.editor())
	if err != nil || len(save.shares) != 1 {
		t.Fatalf("shares = %#v, %v", save.shares, err)
	}
	landed, _ := json.Marshal(map[string]any{
		"folders": []any{map[string]any{"id": "docs", "label": "Documents", "devices": []any{save.shares[0].after}}},
		"devices": []any{map[string]any{"deviceID": "REMOTE", "name": "Remote"}},
		"options": map[string]any{}, "gui": map[string]any{"address": "127.0.0.1:8384"},
	})
	client.mu.Lock()
	client.configDocument = landed
	client.mu.Unlock()
	if result := saveDeviceSharing(t, model); result.err != nil {
		t.Fatalf("retry refused: %v", result.err)
	}
}

// flakyShareClient adds devices, and fails the first folder write.
type flakyShareClient struct {
	*fakeClient
	adds, replaces []string
	failed         bool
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

// After an add whose sharing failed, the next save said "device id is already
// configured" and could never work.
func TestHalfSavedDeviceAddCanBeFinished(t *testing.T) {
	t.Parallel()
	client := &flakyShareClient{fakeClient: deviceSharingClient()}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceDevice, "", true)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, model.editor().form, "deviceID", "NEWDEV")
	share := findFolderMembership(t, model.editor().form, "docs")
	share.boolValue, share.changed = true, true
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("not saveable: %v", model.editor().err)
	}
	model, _ = model.updateEditorSaved(command().(editorSavedMsg))
	if model.editor() == nil || model.editor().err == nil || len(client.adds) != 1 {
		t.Fatalf("first save: editor %#v, adds %q", model.editor(), client.adds)
	}
	// Syncthing now knows the device, as the next hydration would show.
	model.snapshot.Config.Devices = append(model.snapshot.Config.Devices, syncthing.Device{DeviceID: "NEWDEV"})
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("retry refused: %v", model.editor().err)
	}
	if result := command().(editorSavedMsg); result.err != nil {
		t.Fatalf("retry failed: %v", result.err)
	}
	if len(client.adds) != 1 || !slices.Equal(client.replaces, []string{"folder/docs", "device/NEWDEV"}) {
		t.Fatalf("retry wrote adds %q, replaces %q", client.adds, client.replaces)
	}
}

// defaultIgnoresClient offers "*.def" as the default ignore patterns.
type defaultIgnoresClient struct{ folderAddOrderClient }

func (c *defaultIgnoresClient) Section(context.Context, syncthing.ConfigSection) (json.RawMessage, error) {
	return json.RawMessage(`{"lines":["*.def"]}`), nil
}

// A-28: Add folder showed the default ignore patterns, but the new folder got
// none of them when they were left as they were.
func TestNewFolderGetsTheDefaultIgnoresItShows(t *testing.T) {
	t.Parallel()
	client := &defaultIgnoresClient{folderAddOrderClient{fakeClient: &fakeClient{}}}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceFolder, "", true)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, model.editor().form, "id", "defs")
	setFormField(t, model.editor().form, "path", "/data/defs")
	save, err := model.prepareEditorSave(*model.editor())
	if err != nil {
		t.Fatal(err)
	}
	if !save.ignoreChanged || !slices.Equal(save.patterns, []string{"*.def"}) {
		t.Fatalf("new folder ignores: changed %v, patterns %q", save.ignoreChanged, save.patterns)
	}
}
