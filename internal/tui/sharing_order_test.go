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

// A-10: a folder add whose ignore patterns failed stayed paused without them,
// and saving again said "folder id must be unique".
func TestHalfSavedFolderAddCanBeFinished(t *testing.T) {
	t.Parallel()
	client := &flakyIgnoresClient{defaultIgnoresClient: defaultIgnoresClient{folderAddOrderClient{fakeClient: &fakeClient{}}}}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceFolder, "", true)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, model.editor().form, "id", "half")
	setFormField(t, model.editor().form, "path", "/data/half")
	model, command = model.saveEditor()
	model, _ = model.updateEditorSaved(command().(editorSavedMsg))
	if model.editor() == nil || model.editor().err == nil ||
		!strings.Contains(model.editor().err.Error(), "kept paused") {
		t.Fatalf("first save: %#v", model.editor())
	}
	model.snapshot.Config.Folders = append(model.snapshot.Config.Folders, syncthing.Folder{ID: "half"})
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("retry refused: %v", model.editor().err)
	}
	if result := command().(editorSavedMsg); result.err != nil {
		t.Fatalf("retry failed: %v", result.err)
	}
	want := []string{"add paused=true", "ignores failed", "ignores", "replace folder/half"}
	if !slices.Equal(client.calls, want) {
		t.Fatalf("calls %q, want %q", client.calls, want)
	}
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

func TestNewFolderOnTheBareDefaultPathIsRefused(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &defaultPathClient{fakeClient: &fakeClient{}, path: "~"}, Options{})
	model.loading = false
	model, command := model.openResourceEditor(syncthing.ResourceFolder, "", true)
	model, _ = model.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, model.editor().form, "id", "notes")
	if _, err := model.prepareEditorSave(*model.editor()); err == nil ||
		!strings.Contains(err.Error(), "default folder path") {
		t.Fatalf("saving on ~ itself: %v", err)
	}
	setFormField(t, model.editor().form, "path", "~/notes")
	if _, err := model.prepareEditorSave(*model.editor()); err != nil {
		t.Fatalf("a directory inside the default path was refused: %v", err)
	}
}

// lostAnswerClient adds a folder but loses the answer; landed says whether
// Syncthing really has it afterwards.
type lostAnswerClient struct {
	folderAddOrderClient
	landed bool
}

func (c *lostAnswerClient) AddResource(_ context.Context, _ syncthing.ResourceKind, _ json.RawMessage) error {
	c.calls = append(c.calls, "add")
	return errors.New("Syncthing returned HTTP 502")
}

func (c *lostAnswerClient) Resource(_ context.Context, _ syncthing.ResourceKind, id string) (json.RawMessage, error) {
	if !c.landed || !slices.Contains(c.calls, "add") {
		return nil, errors.New("Syncthing returned HTTP 404")
	}
	return json.RawMessage(`{"id":"` + id + `","path":"/data/twice"}`), nil
}

// T11 (from the GUI): after a lost answer the add could only be repeated, and
// the TUI then said "folder id must be unique", leaving the user unsure.
func TestAddWithALostAnswerIsTakenAsDone(t *testing.T) {
	t.Parallel()
	for _, landed := range []bool{true, false} {
		client := &lostAnswerClient{folderAddOrderClient: folderAddOrderClient{fakeClient: &fakeClient{}}, landed: landed}
		model := New(context.Background(), client, Options{})
		err := model.writeEditorDocument(context.Background(), editorSave{
			editor:   editorState{add: true, resourceKind: syncthing.ResourceFolder},
			identity: "twice",
			document: json.RawMessage(`{"id":"twice","path":"/data/twice"}`),
		})
		if (err == nil) != landed || len(client.calls) != 1 {
			t.Errorf("landed %v: error %v, calls %q", landed, err, client.calls)
		}
	}
}

// T11 (from the GUI), A-11, B-17: a second folder could be put on the
// directory of another one, and both then synced the same files.
func TestTwoFoldersOnOneDirectoryAreRefused(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "Docs", Path: "/data/docs"}}
	for _, path := range []string{"/data/docs", "/data/docs/"} {
		err := model.validateFolderFields(editorState{add: true}, map[string]any{"id": "other", "path": path})
		if err == nil || !strings.Contains(err.Error(), `"Docs" already syncs this directory`) {
			t.Errorf("path %q: %v", path, err)
		}
	}
	if err := model.validateFolderFields(editorState{}, map[string]any{"id": "docs", "path": "/data/docs"}); err != nil {
		t.Errorf("editing the folder itself was refused: %v", err)
	}
	if err := model.validateFolderFields(editorState{add: true}, map[string]any{"id": "other", "path": "/data/docs2"}); err != nil {
		t.Errorf("a different directory was refused: %v", err)
	}
}

// B-18 and T11 (from the GUI): a path that is not a full path was accepted,
// and Syncthing then took it and never found it; spaces at the end are part
// of a directory's name.
func TestFolderPathMustBeFull(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	for path, ok := range map[string]bool{
		"/data/music": true, "~/Music": true, "~": true, `C:\Sync\Music`: true, "D:/Music": true,
		`\\server\share`: true, "Music": false, "./Music": false, "data/music": false,
	} {
		err := model.validateFolderFields(editorState{add: true}, map[string]any{"id": "music", "path": path})
		if (err == nil) != ok {
			t.Errorf("path %q: %v", path, err)
		}
	}
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "own", Label: "Own", Path: "/data/Own"}}
	if err := model.validateFolderFields(editorState{add: true}, map[string]any{"id": "other", "path": "/data/Own "}); err != nil {
		t.Errorf("a directory whose name ends in a space was taken for another: %v", err)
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
