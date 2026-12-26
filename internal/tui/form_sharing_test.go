// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// deviceSharingClient knows the device REMOTE and a folder not shared with it.
func deviceSharingClient() *fakeClient {
	return &fakeClient{configDocument: json.RawMessage(`{
		"folders":[{"id":"docs","label":"Documents","devices":[]}],
		"devices":[{"deviceID":"REMOTE","name":"Remote"}],
		"options":{},"gui":{"address":"127.0.0.1:8384"}
	}`)}
}

func shareFolder(t *testing.T, m Model, folderID string) *formField {
	t.Helper()
	share := findFolderMembership(t, m.editor().form, folderID)
	share.boolValue, share.changed = true, true
	return share
}

// sharingEditor edits REMOTE, with the folder docs just shared.
func sharingEditor(t *testing.T, client *fakeClient) (Model, *formField) {
	t.Helper()
	m, command := clientModel(client).openResourceEditor(syncthing.ResourceDevice, "REMOTE")
	m = loadedEditor(t, m, command)
	return m, shareFolder(t, m, "docs")
}

// Making a device untrusted and giving its folder a password in one save wrote
// the device first; Syncthing then dropped the folder, which had no password yet.
func TestEditedDeviceWritesSharingBeforeItself(t *testing.T) {
	t.Parallel()
	client := deviceSharingClient()
	m, share := sharingEditor(t, client)
	share.input.SetValue("secret")
	untrusted := findFormField(t, m.editor().form, "untrusted")
	untrusted.boolValue, untrusted.changed = true, true
	_, saved := savedEditor(t, m)
	if saved.err != nil || len(client.writes) != 2 ||
		!strings.HasPrefix(client.writes[0], "replace folder/docs ") || !strings.Contains(client.writes[0], `"encryptionPassword":"secret"`) ||
		!strings.HasPrefix(client.writes[1], "replace device/REMOTE ") || !strings.Contains(client.writes[1], `"untrusted":true`) {
		t.Fatalf("error %v, written: %q", saved.err, client.writes)
	}
}

// A save that lands partly says what landed, closes and reloads; the user
// goes on from what Syncthing has then.
func TestHalfSavedDeviceAddSaysWhatLandedAndReloads(t *testing.T) {
	t.Parallel()
	client := deviceSharingClient()
	client.refuse = "replace folder"
	m, command := clientModel(client).openNewResourceEditor(syncthing.ResourceDevice, nil)
	m = loadedEditor(t, m, command)
	setFormField(t, m.editor().form, "deviceID", "NEWDEV")
	shareFolder(t, m, "docs")
	m, saved := savedEditor(t, m)
	m, _ = m.updateEditorSaved(saved)
	if m.editor() != nil || m.err == nil || !strings.Contains(m.err.Error(), "saved: device added; not saved: sharing of docs") ||
		!m.loading || len(client.writes) != 1 {
		t.Fatalf("after a partial save: editor %v, err %v, reloading %v, written: %q", m.editor() != nil, m.err, m.loading, client.writes)
	}
}

func TestDeviceSharingKeepsConcurrentFolderChanges(t *testing.T) {
	t.Parallel()
	client := deviceSharingClient()
	m, _ := sharingEditor(t, client)
	client.configDocument = json.RawMessage(`{
		"folders":[{"id":"docs","label":"Renamed","devices":[{"deviceID":"OTHER"}]}],
		"devices":[{"deviceID":"REMOTE","name":"Remote"}]
	}`)
	_, saved := savedEditor(t, m)
	want := `replace folder/docs {"devices":[{"deviceID":"OTHER"},{"deviceID":"REMOTE","encryptionPassword":""}],"id":"docs","label":"Renamed"}`
	if saved.err != nil || client.writes[0] != want {
		t.Fatalf("error %v, written: %q, want first %q", saved.err, client.writes, want)
	}
}

func TestDeviceSharingRefusesChangedMembership(t *testing.T) {
	t.Parallel()
	client := deviceSharingClient()
	m, _ := sharingEditor(t, client)
	client.configDocument = json.RawMessage(`{
		"folders":[{"id":"docs","devices":[{"deviceID":"REMOTE","encryptionPassword":"x"}]}],
		"devices":[{"deviceID":"REMOTE","name":"Remote"}]
	}`)
	if _, saved := savedEditor(t, m); !errors.Is(saved.err, errConfigChanged) || len(client.writes) != 0 {
		t.Fatalf("error %v, written: %q", saved.err, client.writes)
	}
}

func TestDeviceFormWritesEveryChangedShare(t *testing.T) {
	t.Parallel()
	client := &fakeClient{configDocument: json.RawMessage(`{
		"devices":[{"deviceID":"REMOTE","name":"Old"}],
		"folders":[
			{"id":"alpha","devices":[{"deviceID":"REMOTE","encryptionPassword":"secret"}]},
			{"id":"beta","devices":[]},
			{"id":"gamma","devices":[{"deviceID":"REMOTE"}]}
		]
	}`)}
	m, command := clientModel(client).openResourceEditor(syncthing.ResourceDevice, "REMOTE")
	m = loadedEditor(t, m, command)
	alpha := findFolderMembership(t, m.editor().form, "alpha")
	alpha.boolValue, alpha.changed = false, true
	shareFolder(t, m, "beta").input.SetValue("new-secret")
	setFormField(t, m.editor().form, "name", "New")
	_, saved := savedEditor(t, m)
	want := []string{
		`replace folder/alpha {"devices":[],"id":"alpha"}`,
		`replace folder/beta {"devices":[{"deviceID":"REMOTE","encryptionPassword":"new-secret"}],"id":"beta"}`,
		`replace device/REMOTE {"deviceID":"REMOTE","name":"New"}`,
	}
	if saved.err != nil || !slices.Equal(client.writes, want) {
		t.Fatalf("error %v, written: %q, want %q", saved.err, client.writes, want)
	}
}

// Taking one device out must not give its password to the next in the list.
func TestFolderSharingKeepsSecretsWithTheirDevice(t *testing.T) {
	t.Parallel()
	client := &fakeClient{resource: json.RawMessage(`{"id":"docs","path":"/data","devices":[
		{"deviceID":"LOCAL"},
		{"deviceID":"FIRST","encryptionPassword":"first-secret"},
		{"deviceID":"SECOND","encryptionPassword":"second-secret"}
	]}`)}
	m := clientModel(client)
	m.snapshot.System.MyID = "LOCAL"
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "FIRST"}, {DeviceID: "SECOND"}}
	m, command := m.openResourceEditor(syncthing.ResourceFolder, "docs")
	m = loadedEditor(t, m, command)
	first := findFormField(t, m.editor().form, "devices")
	first.boolValue, first.changed = false, true
	_, saved := savedEditor(t, m)
	want := `replace folder/docs {"devices":[{"deviceID":"LOCAL"},` +
		`{"deviceID":"SECOND","encryptionPassword":"second-secret"}],"id":"docs","path":"/data"}`
	if saved.err != nil || !slices.Equal(client.writes, []string{want}) {
		t.Fatalf("error %v, written: %q, want %q", saved.err, client.writes, want)
	}
}

func TestSharedDeviceWithoutPasswordStaysClean(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder},
		`{"id":"folder","path":"/data","devices":[{"deviceID":"LOCAL"},{"deviceID":"REMOTE"}]}`,
		formContext{myID: "LOCAL", devices: []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"}}})
	member := findFormField(t, form, "devices")
	if member.input.Value() != "" || member.displayValue() != "[x]" || form.dirty() {
		t.Fatalf("password %q, shown as %q, changed %t", member.input.Value(), member.displayValue(), form.dirty())
	}
}
