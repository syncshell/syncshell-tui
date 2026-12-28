// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"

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

// loadedEditor answers what an opened editor reads and returns it with its form.
func loadedEditor(t *testing.T, m Model, command tea.Cmd) Model {
	t.Helper()
	m, _ = m.updateEditorLoaded(command().(editorLoadedMsg))
	if m.editor().form == nil {
		t.Fatalf("no form: %v", m.editor().err)
	}
	return m
}

// "Edit folder sharing: ..." opened the folder form on "General".
func TestEditFolderSharingOpensTheSharingTab(t *testing.T) {
	t.Parallel()
	m := clientModel(&fakeClient{
		resource: json.RawMessage(`{"id":"docs","label":"docs","path":"/data/docs","devices":[]}`),
	})
	m, command := m.dispatchAction(actionEntry{kind: actionEditFolderSharing, target: "docs"})
	form := loadedEditor(t, m, command).editor().form
	if name := form.tabs[form.tab].name; name != "Sharing" {
		t.Fatalf("opened on tab %q", name)
	}
}

func TestOfferedFolderKeepsTheOfferAndItsDevices(t *testing.T) {
	t.Parallel()
	client := &fakeClient{defaults: json.RawMessage(`{"id":"","path":"","devices":[]}`)}
	m := clientModel(client)
	m.snapshot.System.MyID = "LOCAL"
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"}}
	m.snapshot.PendingFolders = map[string]syncthing.PendingFolder{"offered-id": {
		OfferedBy: map[string]syncthing.FolderOffer{"REMOTE": {Label: "Offered folder"}},
	}}
	m.noticeID = "folder-offered-id-REMOTE"
	m, command := m.dispatchNoticeAction(actionNoticeAddFolder)
	m = loadedEditor(t, m, command)
	setFormField(t, m.editor().form, "path", "/data/offered")
	if _, saved := savedEditor(t, m); saved.err != nil {
		t.Fatal(saved.err)
	}
	want := `add folder {"devices":[{"deviceID":"REMOTE","encryptionPassword":""},{"deviceID":"LOCAL","encryptionPassword":""}],` +
		`"id":"offered-id","label":"Offered folder","path":"/data/offered"}`
	if len(client.writes) != 1 || client.writes[0] != want {
		t.Fatalf("written: %q\nwant: %q", client.writes, want)
	}
}

// An accepted offer was put on the default folder path itself, so every
// other folder in that directory, or the whole home, was shared.
func TestOfferedFolderGetsItsOwnDirectory(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ base, separator, want string }{
		{"~", "/", "~/Incoming Docs"},
		{"/data/sync/", "/", "/data/sync/Incoming Docs"},
		{`C:\Sync`, `\`, `C:\Sync\Incoming Docs`},
	} {
		defaults, _ := json.Marshal(map[string]any{"id": "", "path": test.base})
		m := clientModel(&fakeClient{defaults: defaults})
		m.snapshot.System.PathSeparator = test.separator
		m, command := m.openNewResourceEditor(syncthing.ResourceFolder,
			map[string]any{"id": "incoming-docs", "label": "Incoming Docs"})
		form := loadedEditor(t, m, command).editor().form
		if got := findFormField(t, form, "path").input.Value(); got != test.want {
			t.Errorf("default %q: path %q, want %q", test.base, got, test.want)
		}
	}
}

// An offered folder saved under another ID was a new folder unrelated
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
	form := newForm(t, editorState{ignoreFolderID: "folder"}, `{"ignore":[]}`, formContext{})
	m := slotModel()
	m.task = &editorState{form: form}
	m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyEnter}, keyPress('p'))
	if value := findFormField(t, form, "ignore").area.Value(); value != "p" || m.operation != "" {
		t.Fatalf("p in a text: value %q, operation %q", value, m.operation)
	}
}

// Ctrl+c and y during a save cancelled it halfway; one change landed and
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

func TestAChangedFormAsksBeforeItCloses(t *testing.T) {
	t.Parallel()
	client := &fakeClient{configDocument: json.RawMessage(
		`{"options":{"minHomeDiskFree":{"value":1,"unit":"%"}},"gui":{},"folders":[],"devices":[]}`)}
	m := clientModel(client)
	m.updatedAt = time.Now()
	m.width, m.height = 120, 36
	esc, enter := tea.KeyPressMsg{Code: tea.KeyEscape}, tea.KeyPressMsg{Code: tea.KeyEnter}

	m, command := m.openSettingsEditor("General")
	m = loadedEditor(t, m, command)
	if m = sendAll(m, esc); m.editor() != nil {
		t.Fatal("esc does not close an unchanged form")
	}

	m, command = m.openSettingsEditor("General")
	m = loadedEditor(t, m, command)
	m = sendAll(m, enter, keyPress('7'), enter, esc)
	if !strings.Contains(screen(m), "Discard unsaved changes?") {
		t.Fatalf("no question:\n%s", screen(m))
	}
	for _, no := range []tea.KeyPressMsg{keyPress('n'), esc} {
		m = sendAll(m, no)
		if strings.Contains(screen(m), "Discard") || !strings.Contains(screen(m), "17") {
			t.Fatalf("%s does not go back to what was typed:\n%s", no, screen(m))
		}
		m = sendAll(m, esc)
	}
	if m = sendAll(m, keyPress('y')); m.editor() != nil || len(client.writes) != 0 {
		t.Fatalf("y does not just close the form; written: %q", client.writes)
	}
}

// The sentence about secrets stood below every form, also without any.
func TestNoteOnSecretsNeedsASecret(t *testing.T) {
	t.Parallel()
	const note = "Secret values"
	m := clientModel(&fakeClient{configDocument: json.RawMessage(`{"gui":{"user":"me","password":"hash"},"options":{},"folders":[],"devices":[{"deviceID":"LOCAL","name":"Old"}]}`)})
	m.snapshot.System.MyID = "LOCAL"
	m.width, m.height = 100, 40
	settings, command := m.openSettingsEditor("GUI")
	if view := ansi.Strip(loadedEditor(t, settings, command).editorView()); !strings.Contains(view, note) || !strings.Contains(view, secretPlaceholder) {
		t.Errorf("the hidden password is not explained in\n%s", view)
	}
	device, command := m.openNewResourceEditor(syncthing.ResourceDevice, nil)
	if view := ansi.Strip(loadedEditor(t, device, command).editorView()); strings.Contains(view, note) {
		t.Errorf("a form without secrets explains them in\n%s", view)
	}
}
