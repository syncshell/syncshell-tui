// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestValidateEditorFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		editor   editorState
		document string
		valid    bool
	}{
		{"folder", editorState{resourceKind: syncthing.ResourceFolder},
			`{"id":"docs","path":"/data"}`, true},
		{"folder path", editorState{resourceKind: syncthing.ResourceFolder},
			`{"id":"docs","path":""}`, false},
		{"options", editorState{settings: true},
			`{"gui":{"address":"127.0.0.1:8384"},"options":{"maxRecvKbps":0,"maxSendKbps":42,"minHomeDiskFree":{"value":1}}}`, true},
		{"negative rate", editorState{settings: true},
			`{"gui":{"address":"127.0.0.1:8384"},"options":{"maxRecvKbps":-1}}`, false},
		{"GUI TCP", editorState{settings: true},
			`{"gui":{"address":"127.0.0.1:8384"}}`, true},
		{"GUI privileged port", editorState{settings: true},
			`{"gui":{"address":"127.0.0.1:443"}}`, false},
		{"GUI Unix", editorState{settings: true},
			`{"gui":{"address":"/run/user/1000/syncthing.sock","unixSocketPermissions":"0660"}}`, true},
		{"GUI Unix permissions", editorState{settings: true},
			`{"gui":{"address":"unix:///tmp/syncthing.sock","unixSocketPermissions":"0899"}}`, false},
		{"array", editorState{settings: true}, `[]`, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := (Model{}).validateEditorFields(test.editor, json.RawMessage(test.document))
			if (err == nil) != test.valid {
				t.Fatalf("error = %v, valid = %t", err, test.valid)
			}
		})
	}
}

func TestFolderValidationRequiresSafeVersioningAndEncryption(t *testing.T) {
	t.Parallel()
	model := Model{snapshot: syncthing.Snapshot{
		Config: syncthing.Config{Devices: []syncthing.Device{{
			DeviceID: "UNTRUSTED", Untrusted: true,
		}}},
	}}
	editor := editorState{resourceKind: syncthing.ResourceFolder, add: true}
	invalid := json.RawMessage(`{
		"id":"folder","path":"/data","type":"sendreceive",
		"versioning":{"type":"simple","params":{"keep":"0","cleanoutDays":"0"}},
		"devices":[{"deviceID":"UNTRUSTED","encryptionPassword":""}]
	}`)
	if err := model.validateEditorFields(editor, invalid); err == nil {
		t.Fatal("unsafe folder configuration was accepted")
	}
	valid := json.RawMessage(`{
		"id":"folder","path":"/data","type":"sendreceive",
		"versioning":{"type":"simple","params":{"keep":"5","cleanoutDays":"0"}},
		"devices":[{"deviceID":"UNTRUSTED","encryptionPassword":"secret"}]
	}`)
	if err := model.validateEditorFields(editor, valid); err != nil {
		t.Fatalf("valid folder configuration: %v", err)
	}
}

// A folder whose versioning leaves parameters out, as Syncthing allows, could
// not be saved at all, whatever was changed.
func TestVersioningWithoutOptionalParametersIsValid(t *testing.T) {
	t.Parallel()
	for name, folder := range map[string]map[string]any{
		"simple keep only": {"versioning": map[string]any{"type": "simple", "params": map[string]any{"keep": "5"}}},
		"simple no params": {"versioning": map[string]any{"type": "simple", "params": map[string]any{}}},
		"trashcan none":    {"versioning": map[string]any{"type": "trashcan"}},
	} {
		if err := validateVersioning(folder); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]any{"versioning": map[string]any{"type": "simple",
		"params": map[string]any{"keep": "5", "cleanoutDays": "-1"}}}
	if validateVersioning(bad) == nil {
		t.Error("a negative cleanoutDays that is present still has to fail")
	}
}

// One rule for where a folder syncs: a full path, not the default folder
// path, not another folder's directory, and nothing above them. A remote
// label such as "." or ".." must not widen the suggested directory either.
func TestFolderPathCheck(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.System.Tilde = "/home/me"
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Path: "/data/docs"}, {ID: "inner", Path: "/data/docs/inner"},
		{ID: "documents", Path: "/home/me/Documents"}, {ID: "videos", Path: "~/Videos"}}
	editor := editorState{add: true, defaultPath: "~"}
	for path, ok := range map[string]bool{
		"~/Music": true, `C:\Sync\Music`: true, "D:/Music": true, `\\server\share`: true, "/data/docs ": true,
		"/data/other": true, "Music": false, "./Music": false, "~": false, "~/": false, "~/.": false,
		"~/..": false, "/data/docs": false, "/data/docs/": false, "/data": false, "/": false,
		"~/Documents": false, "/home/me/Videos": false, "/home/me": false, "/home/me/Music": true,
	} {
		if err := model.checkFolderPath(editor, "new", path); (err == nil) != ok {
			t.Errorf("path %q: %v", path, err)
		}
	}
	// "docs" holds another folder already; only a new location is checked.
	edit := editorState{baseline: json.RawMessage(`{"id":"docs","path":"/data/docs"}`)}
	for path, ok := range map[string]bool{"/data/docs": true, "/data": false} {
		if err := model.validateFolderFields(edit, map[string]any{"id": "docs", "path": path}); (err == nil) != ok {
			t.Errorf("editing docs at %q: %v", path, err)
		}
	}
}
