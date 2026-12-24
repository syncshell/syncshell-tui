// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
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

// A save that lands partly says what landed, closes and reloads; the user
// goes on from what Syncthing has then.
func TestHalfSavedDeviceAddSaysWhatLandedAndReloads(t *testing.T) {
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
	if model.editor() != nil || model.err == nil || !strings.Contains(model.err.Error(), "device added, but sharing was not updated") ||
		!model.loading || len(client.adds) != 1 {
		t.Fatalf("after a partial save: editor %v, err %v, reloading %v, adds %q", model.editor() != nil, model.err, model.loading, client.adds)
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

// flakyIgnoresClient fails the first ignore write and records folder writes.
type flakyIgnoresClient struct {
	defaultIgnoresClient
	failed bool
}

func (c *flakyIgnoresClient) ReplaceIgnorePatterns(context.Context, string, []string) error {
	if !c.failed {
		c.failed = true
		c.calls = append(c.calls, "ignores failed")
		return errors.New("HTTP 500")
	}
	c.calls = append(c.calls, "ignores")
	return nil
}

func (c *flakyIgnoresClient) ReplaceResource(_ context.Context, kind syncthing.ResourceKind, id string, _ json.RawMessage) error {
	c.calls = append(c.calls, "replace "+string(kind)+"/"+id)
	return nil
}

// defaultPathClient has a default folder path, as Syncthing often has "~".
type defaultPathClient struct {
	*fakeClient
	path string
}

func (c *defaultPathClient) DefaultResource(context.Context, syncthing.ResourceKind) (json.RawMessage, error) {
	return json.Marshal(map[string]any{"id": "", "label": "", "path": c.path, "devices": []any{}})
}

func formPath(t *testing.T, form *formState) string {
	t.Helper()
	for _, tab := range form.tabs {
		for _, field := range tab.fields {
			if field.spec.path == "path" {
				return field.input.Value()
			}
		}
	}
	t.Fatal("no path field")
	return ""
}

// B-30: an accepted offer was put on the default folder path itself, so every
// other folder in that directory, or the whole home, was shared.
func TestOfferedFolderGetsItsOwnDirectory(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ base, separator, want string }{
		{"~", "/", "~/Incoming Docs"},
		{"/data/sync/", "/", "/data/sync/Incoming Docs"},
		{`C:\Sync`, `\`, `C:\Sync\Incoming Docs`},
	} {
		model := New(context.Background(), &defaultPathClient{fakeClient: &fakeClient{}, path: test.base}, Options{})
		model.loading = false
		model.snapshot.System.PathSeparator = test.separator
		model, command := model.openPrefilledResourceEditor(syncthing.ResourceFolder,
			map[string]any{"id": "incoming-docs", "label": "Incoming Docs"})
		model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
		if got := formPath(t, model.editor().form); got != test.want {
			t.Errorf("default %q: path %q, want %q", test.base, got, test.want)
		}
	}
}

// B-26: an offered folder saved under another ID was a new folder unrelated
// to the offer, and the peer got an offer for it in turn.
func TestOfferedFolderKeepsItsID(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	editor := editorState{add: true, prefill: map[string]any{"id": "incoming-docs", "label": "Incoming Docs"}}
	if err := model.validateFolderFields(editor, map[string]any{"id": "my-own-id", "path": "/data/Incoming Docs"}); err == nil {
		t.Fatal("an offer was accepted under another folder id")
	}
	if err := model.validateFolderFields(editor, map[string]any{"id": "incoming-docs", "path": "/data/Incoming Docs"}); err != nil {
		t.Fatalf("the offered id was refused: %v", err)
	}
}

// One rule for where a folder syncs: a full path, not the default folder
// path, not another folder's directory, and nothing above them. A remote
// label such as "." or ".." must not widen the suggested directory either.
func TestFolderPathCheck(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "Docs", Path: "/data/docs"}}
	editor := editorState{add: true, defaultPath: "~"}
	for path, ok := range map[string]bool{
		"~/Music": true, `C:\Sync\Music`: true, "D:/Music": true, `\\server\share`: true, "/data/docs ": true,
		"/data/other": true, "Music": false, "./Music": false, "~": false, "~/": false, "~/.": false,
		"~/..": false, "/data/docs": false, "/data/docs/": false, "/data": false, "/": false,
	} {
		if err := model.checkFolderPath(editor, "new", path); (err == nil) != ok {
			t.Errorf("path %q: %v", path, err)
		}
	}
	if err := model.checkFolderPath(editorState{}, "docs", "/data/docs"); err != nil {
		t.Errorf("a folder's own directory was refused: %v", err)
	}
}
