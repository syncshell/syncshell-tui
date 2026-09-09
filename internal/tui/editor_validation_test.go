// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"testing"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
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
		{"options", editorState{section: syncthing.SectionOptions},
			`{"maxRecvKbps":0,"maxSendKbps":42,"minHomeDiskFree":{"value":1}}`, true},
		{"negative rate", editorState{section: syncthing.SectionOptions},
			`{"maxRecvKbps":-1}`, false},
		{"GUI TCP", editorState{section: syncthing.SectionGUI},
			`{"address":"127.0.0.1:8384"}`, true},
		{"GUI privileged port", editorState{section: syncthing.SectionGUI},
			`{"address":"127.0.0.1:443"}`, false},
		{"GUI Unix", editorState{section: syncthing.SectionGUI},
			`{"address":"/run/user/1000/syncthing.sock","unixSocketPermissions":"0660"}`, true},
		{"GUI Unix permissions", editorState{section: syncthing.SectionGUI},
			`{"address":"unix:///tmp/syncthing.sock","unixSocketPermissions":"0899"}`, false},
		{"array", editorState{section: syncthing.SectionOptions}, `[]`, false},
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
