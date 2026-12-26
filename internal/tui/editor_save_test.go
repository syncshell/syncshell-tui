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

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// savedEditor saves the open editor and returns the answer.
func savedEditor(t *testing.T, m Model) (Model, editorSavedMsg) {
	t.Helper()
	m, command := m.saveEditor()
	if command == nil {
		t.Fatalf("not saveable: %v", m.editor().err)
	}
	return m, command().(editorSavedMsg)
}

func TestResourceEditorPreservesUnknownFields(t *testing.T) {
	t.Parallel()
	client := &fakeClient{resource: json.RawMessage(
		`{"future":{"enabled":true},"id":"folder","label":"Old","path":"/data"}`)}
	m, command := clientModel(client).openResourceEditor(syncthing.ResourceFolder, "folder")
	m = loadedEditor(t, m, command)
	setFormField(t, m.editor().form, "label", "New")
	if _, saved := savedEditor(t, m); saved.err != nil {
		t.Fatal(saved.err)
	}
	want := []string{`replace folder/folder {"future":{"enabled":true},"id":"folder","label":"New","path":"/data"}`}
	if !slices.Equal(client.writes, want) {
		t.Fatalf("written: %q, want %q", client.writes, want)
	}
}

// Only the renamed field is written; the API key and unknown keys are not.
func TestSettingsEditorWritesOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	client := &fakeClient{configDocument: json.RawMessage(`{
		"future":{"enabled":true},
		"folders":[],
		"devices":[{"deviceID":"LOCAL","name":"Old"}],
		"options":{"minHomeDiskFree":{"value":1,"unit":"%"},"urAccepted":-1},
		"gui":{"address":"127.0.0.1:8384","apiKey":"secret"}
	}`)}
	m := clientModel(client)
	m.snapshot.System.MyID = "LOCAL"
	m, command := m.openSettingsEditor("General")
	m = loadedEditor(t, m, command)
	setFormField(t, m.editor().form, "devices.0.name", "Local")
	_, saved := savedEditor(t, m)
	if want := []string{`patch device/LOCAL {"name":"Local"}`}; saved.err != nil || !slices.Equal(client.writes, want) {
		t.Fatalf("error %v, written: %q, want %q", saved.err, client.writes, want)
	}
}

func TestEditorRefusesConcurrentExternalChange(t *testing.T) {
	t.Parallel()
	client := &fakeClient{resource: json.RawMessage(`{"id":"alpha","label":"Original","path":"/data"}`)}
	m, command := clientModel(client).openResourceEditor(syncthing.ResourceFolder, "alpha")
	m = loadedEditor(t, m, command)
	setFormField(t, m.editor().form, "label", "Mine")
	client.resource = json.RawMessage(`{"id":"alpha","label":"External","path":"/data"}`)
	m, saved := savedEditor(t, m)
	m, _ = m.updateEditorSaved(saved)
	if !errors.Is(saved.err, errConfigChanged) || len(client.writes) != 0 || m.editor().err == nil {
		t.Fatalf("a stale draft was saved: %v, written: %q", saved.err, client.writes)
	}
}

// A device added elsewhere while the add form was open was replaced
// by the form's defaults; Syncthing's add overwrites one of the same ID.
func TestAddDoesNotReplaceOneAddedMeanwhile(t *testing.T) {
	t.Parallel()
	client := &fakeClient{resource: json.RawMessage(`{"deviceID":"NEW-DESKTOP","name":"added-outside","maxSendKbps":5}`)}
	save := editorSave{identity: "NEW-DESKTOP", document: json.RawMessage(`{"deviceID":"NEW-DESKTOP","name":"new-desktop"}`),
		editor: editorState{add: true, resourceKind: syncthing.ResourceDevice}}
	if err := clientModel(client).persistEditor(context.Background(), save); err == nil || len(client.writes) != 0 {
		t.Fatalf("err %v, written: %q", err, client.writes)
	}
}

func TestNewFolderAppliesIgnoresBeforeItStarts(t *testing.T) {
	t.Parallel()
	for paused, want := range map[bool][]string{
		false: {`add folder {"id":"new","paused":true}`, `ignores new ["*.tmp"]`, "pause folder/new false"},
		true:  {`add folder {"id":"new","paused":true}`, `ignores new ["*.tmp"]`},
	} {
		client := &fakeClient{}
		err := clientModel(client).persistEditor(context.Background(), editorSave{
			editor:        editorState{add: true, resourceKind: syncthing.ResourceFolder},
			identity:      "new",
			document:      json.RawMessage(fmt.Sprintf(`{"id":"new","paused":%t}`, paused)),
			patterns:      []string{"*.tmp"},
			ignoreChanged: true,
		})
		if err != nil || !slices.Equal(client.writes, want) {
			t.Errorf("paused %t: error %v, written: %q, want %q", paused, err, client.writes, want)
		}
	}
}

// Default patterns that were left alone are not written: the directory may
// have a .stignore already, and Syncthing keeps no copy of it.
func TestNewFolderKeepsAnIgnoreFileItAlreadyHas(t *testing.T) {
	t.Parallel()
	client := &fakeClient{defaultIgnores: json.RawMessage(`{"lines":["*.def"]}`)}
	m, command := clientModel(client).openNewResourceEditor(syncthing.ResourceFolder, nil)
	m = loadedEditor(t, m, command)
	setFormField(t, m.editor().form, "path", "/data/defs")
	_, saved := savedEditor(t, m)
	if saved.err != nil || len(client.writes) != 1 || !strings.HasPrefix(client.writes[0], "add folder ") {
		t.Fatalf("error %v, written: %q", saved.err, client.writes)
	}
}

// A device ID in another spelling was refused; it is saved in Syncthing's own
// form, in the device, in the shared folder and as the selection.
func TestDeviceIDIsSavedInSyncthingsForm(t *testing.T) {
	t.Parallel()
	for typed, valid := range map[string]bool{"new dev": true, "nonsense": false} {
		client := deviceSharingClient()
		m, command := clientModel(client).openNewResourceEditor(syncthing.ResourceDevice, nil)
		m = loadedEditor(t, m, command)
		setFormField(t, m.editor().form, "deviceID", typed)
		shareFolder(t, m, "docs")
		_, saved := savedEditor(t, m)
		if !valid {
			if saved.err == nil || len(client.writes) != 0 {
				t.Errorf("%q: error %v, written: %q", typed, saved.err, client.writes)
			}
			continue
		}
		if saved.err != nil || saved.identity != "NEWDEV" || len(client.writes) != 2 ||
			!strings.Contains(client.writes[0], `"deviceID":"NEWDEV"`) || !strings.Contains(client.writes[1], `"deviceID":"NEWDEV"`) {
			t.Errorf("%q: error %v, selected %q, written: %q", typed, saved.err, saved.identity, client.writes)
		}
	}
}

// A save that ends the connection dropped a running pause's result, and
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

// Ignore patterns decide what is synced and deleted: they are written as
// typed, only when changed, and never over patterns changed elsewhere.
func TestIgnorePatternsAreWrittenAsTyped(t *testing.T) {
	t.Parallel()
	const folder = `{"id":"docs","path":"/data","type":"sendreceive"}`
	type opener func(Model) (Model, tea.Cmd)
	inFolder := func(m Model) (Model, tea.Cmd) { return m.openResourceEditor(syncthing.ResourceFolder, "docs") }
	alone := func(m Model) (Model, tea.Cmd) { return m.dispatchAction(actionEntry{kind: actionIgnores}) }
	for _, test := range []struct {
		name  string
		open  opener
		field string
		typed string
		want  []string
	}{
		{"alone", alone, "ignore", "*.tmp\n/build", []string{`ignores docs ["*.tmp","/build"]`}},
		{"in the folder", inFolder, "__ignorePatterns", "*.tmp\n/build",
			[]string{"replace folder/docs " + folder, `ignores docs ["*.tmp","/build"]`}},
		{"in the folder, unchanged", inFolder, "__ignorePatterns", "*.tmp", []string{"replace folder/docs " + folder}},
	} {
		for _, changedElsewhere := range []bool{false, true} {
			client := &fakeClient{resource: json.RawMessage(folder), ignores: []string{"*.tmp"}}
			m := clientModel(client)
			m.folderID, m.snapshot.Config.Folders = "docs", []syncthing.Folder{{ID: "docs"}}
			m, command := test.open(m)
			m = loadedEditor(t, m, command)
			field := findFormField(t, m.editor().form, test.field)
			if got := field.area.Value(); got != "*.tmp" {
				t.Fatalf("%s: shows %q", test.name, got)
			}
			field.area.SetValue(test.typed)
			field.changed = true
			want, refused := test.want, changedElsewhere && test.typed != "*.tmp"
			if changedElsewhere {
				client.ignores = []string{"*.tmp", "/new"}
			}
			if refused {
				want = nil
			}
			_, saved := savedEditor(t, m)
			if errors.Is(saved.err, errConfigChanged) != refused || !slices.Equal(client.writes, want) {
				t.Errorf("%s, changed elsewhere %t: error %v, written: %q, want %q",
					test.name, changedElsewhere, saved.err, client.writes, want)
			}
		}
	}
}

// A save takes several requests, and a later one can fail. The form then stayed
// open, and the next try said that somebody else had changed the configuration.
func TestPartlySavedFormSaysWhatWasSaved(t *testing.T) {
	t.Parallel()
	const settings = `{"folders":[{"id":"docs","path":"/data","devices":[]}],"devices":[{"deviceID":"LOCAL","name":"Old"},{"deviceID":"REMOTE"}],
		"options":{"minHomeDiskFree":{"value":1,"unit":"%"},"urAccepted":-1},"gui":{"address":"127.0.0.1:8384"}}`
	text := func(path, value string) func(*testing.T, Model) {
		return func(t *testing.T, m Model) { setFormField(t, m.editor().form, path, value) }
	}
	patterns := func(t *testing.T, m Model) {
		field := findFormField(t, m.editor().form, "__ignorePatterns")
		field.area.SetValue("*.tmp")
		field.changed = true
	}
	for _, test := range []struct {
		name   string
		open   actionEntry
		focus  int
		change []func(*testing.T, Model)
		refuse string
		saved  []string // what the message has to name
	}{
		{"settings", actionEntry{kind: actionSettings}, foldersFocus,
			[]func(*testing.T, Model){text("devices.0.name", "New"), text("options.minHomeDiskFree.value", "2")},
			"patch options", []string{"device LOCAL", "options"}},
		{"folder and its patterns", actionEntry{kind: actionEditFolder}, foldersFocus,
			[]func(*testing.T, Model){text("label", "Docs"), patterns}, "ignores docs", []string{"folder", "ignore patterns"}},
		{"default folder and its patterns", actionEntry{kind: actionDefaultFolder}, foldersFocus,
			[]func(*testing.T, Model){text("label", "Docs"), patterns}, "replace defaults/ignores", []string{"folder", "ignore patterns"}},
		{"device and its sharing", actionEntry{kind: actionEditDevice}, devicesFocus,
			[]func(*testing.T, Model){text("name", "laptop"), func(t *testing.T, m Model) { shareFolder(t, m, "docs") }},
			"replace device", []string{"docs", "device"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := &fakeClient{configDocument: json.RawMessage(settings), refuse: test.refuse}
			m := clientModel(client)
			m.snapshot.System.MyID = "LOCAL"
			m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}}
			m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"}}
			m.focus, m.folderID, m.deviceID = test.focus, "docs", "REMOTE"
			m, command := m.dispatchAction(test.open)
			m = loadedEditor(t, m, command)
			for _, change := range test.change {
				change(t, m)
			}
			m, saved := savedEditor(t, m)
			m, _ = m.updateEditorSaved(saved)
			if len(client.writes) != 1 {
				t.Fatalf("written: %q, want only the first request", client.writes)
			}
			if m.editor() != nil || !m.loading {
				t.Fatalf("the form stays open: %v, reloading %t", saved.err, m.loading)
			}
			for _, want := range append(test.saved, "HTTP 500") {
				if m.err == nil || !strings.Contains(m.err.Error(), want) {
					t.Errorf("the message %q does not name %q", m.err, want)
				}
			}
		})
	}
}
