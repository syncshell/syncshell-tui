// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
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
