// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// savingEditorModel has an editor with unsaved changes whose save is running.
func savingEditorModel(discardAsked bool) Model {
	m := New(context.Background(), &fakeClient{}, Options{})
	m.task = &editorState{saving: true, discardConfirm: discardAsked, form: &formState{
		baseline: map[string]any{"edited": true},
		initial:  json.RawMessage(`{"edited":false}`),
	}}
	return m
}

type recordingClient struct {
	*fakeClient
	added json.RawMessage
}

func (c *recordingClient) DefaultResource(
	context.Context,
	syncthing.ResourceKind,
) (json.RawMessage, error) {
	return json.RawMessage(`{"id":"","path":"","devices":[]}`), nil
}

func (c *recordingClient) AddResource(
	_ context.Context,
	_ syncthing.ResourceKind,
	document json.RawMessage,
) error {
	c.added = append(c.added[:0], document...)
	return nil
}

// B-11: "Edit folder sharing: ..." opened the folder form on "General".
func TestEditFolderSharingOpensTheSharingTab(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), &fakeClient{
		resource: json.RawMessage(`{"id":"docs","label":"docs","path":"/data/docs","devices":[]}`),
	}, Options{})
	m.loading = false
	m, command := m.dispatchAction(actionEntry{kind: actionEditFolderSharing, target: "docs"})
	m, _ = m.updateEditorLoaded(command().(editorLoadedMsg))
	form := m.editor().form
	if form == nil {
		t.Fatalf("no form: %v", m.editor().err)
	}
	if name := form.tabs[form.tab].name; name != "Sharing" {
		t.Fatalf("opened on tab %q", name)
	}
}

func TestOfferedFolderEditorPreservesOfferIdentityAndSharing(t *testing.T) {
	t.Parallel()
	client := &recordingClient{fakeClient: &fakeClient{}}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model.snapshot = syncthing.Snapshot{
		System: syncthing.SystemStatus{MyID: "LOCAL"},
		Config: syncthing.Config{Devices: []syncthing.Device{
			{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"},
		}},
		PendingFolders: map[string]syncthing.PendingFolder{
			"offered-id": {OfferedBy: map[string]syncthing.FolderOffer{
				"REMOTE": {Label: "Offered folder"},
			}},
		},
	}
	model.noticeID = "folder-offered-id-REMOTE"
	model, command := model.dispatchNoticeAction(actionNoticeAddFolder)
	if command == nil {
		t.Fatal("offered folder did not open an editor")
	}
	loaded := command().(editorLoadedMsg)
	model, _ = model.updateEditorLoaded(loaded)
	setFormField(t, model.editor().form, "path", "/data/offered")
	model, command = model.saveEditor()
	if command == nil {
		t.Fatalf("offered folder was not saveable: %v", model.editor().err)
	}
	saved := command().(editorSavedMsg)
	if saved.err != nil {
		t.Fatal(saved.err)
	}
	var added struct {
		ID      string                   `json:"id"`
		Devices []syncthing.FolderDevice `json:"devices"`
	}
	if err := json.Unmarshal(client.added, &added); err != nil {
		t.Fatal(err)
	}
	if added.ID != "offered-id" || !hasMember(added.Devices, "LOCAL") ||
		!hasMember(added.Devices, "REMOTE") {
		t.Fatalf("added folder = %#v", added)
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
		model, command := model.openNewResourceEditor(syncthing.ResourceFolder,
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

func TestEditorTextDoesNotTriggerGlobalAction(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model.link = linkOnline
	model.task = &editorState{title: "Edit", loading: true, requestID: 1}
	model.editor().loading = false
	model.editor().ignoreFolderID = "folder"
	form, err := newDocumentForm(*model.editor(), json.RawMessage(`{"ignore":[]}`), formContext{})
	if err != nil {
		t.Fatal(err)
	}
	model.editor().form = form
	form.update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	updated, _ := model.updateKey(keyPress('p'))
	model = updated
	if value := findFormField(t, form, "ignore").area.Value(); value != "p" {
		t.Fatalf("editor value = %q", value)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.pausedFolders) != 0 || len(client.pausedDevices) != 0 {
		t.Fatal("text input triggered pause action")
	}
}

// T1: ctrl+c and y during a save cancelled it halfway; one change landed and
// the user was told nothing.
func TestDiscardIsRefusedWhileTheSaveRuns(t *testing.T) {
	t.Parallel()
	for _, key := range []tea.KeyPressMsg{{Code: 'q', Text: "q"}, {Code: 'c', Mod: tea.ModCtrl}} {
		m, command := savingEditorModel(false).updateKey(key)
		if command != nil || m.editor() == nil || m.editor().discardConfirm {
			t.Fatalf("%s during a save: command %v, editor %#v", key, command, m.editor())
		}
		if m.feedback != savingFeedback {
			t.Fatalf("%s during a save was refused without a word: %q", key, m.feedback.text)
		}
	}
}

func TestEditorMasksAndRestoresSecrets(t *testing.T) {
	t.Parallel()
	baseline := json.RawMessage(`{"user":"me","password":"secret","nested":{"apiKey":"key"}}`)
	display, err := transformSecrets(baseline, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(display), "secret") || strings.Contains(string(display), `"key"`) ||
		strings.Count(string(display), secretPlaceholder) != 2 {
		t.Fatalf("masked display = %s", display)
	}
	restored, err := restoreSecrets(display, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(restored, baseline) {
		t.Fatalf("restored = %s", restored)
	}
}

func TestConnectionFieldsChanged(t *testing.T) {
	t.Parallel()
	baseline := json.RawMessage(`{"address":"127.0.0.1:8384","apiKey":"secret","theme":"default"}`)
	if connectionFieldsChanged(baseline,
		json.RawMessage(`{"address":"127.0.0.1:8384","apiKey":"secret","theme":"dark"}`)) {
		t.Fatal("theme-only change requires reconnect")
	}
	if !connectionFieldsChanged(baseline,
		json.RawMessage(`{"address":"127.0.0.1:9384","apiKey":"secret","theme":"default"}`)) {
		t.Fatal("address change did not require reconnect")
	}
}
