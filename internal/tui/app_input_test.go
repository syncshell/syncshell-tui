// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestQuitKeysConfirmUnsavedEditorChanges(t *testing.T) {
	t.Parallel()
	for _, key := range []tea.KeyPressMsg{
		{Code: 'q', Text: "q"},
		{Code: 'c', Mod: tea.ModCtrl},
	} {
		model := New(context.Background(), &fakeClient{}, Options{})
		model.task = &editorState{form: &formState{
			baseline: map[string]any{"edited": true},
			initial:  json.RawMessage(`{"edited":false}`),
		}}
		updated, command := model.updateKey(key)
		if command != nil || updated.editor() == nil || !updated.editor().discardConfirm {
			t.Fatalf("%s left editor %#v with command %v", key, updated.editor(), command)
		}
	}
}

func TestQuitKeys(t *testing.T) {
	t.Parallel()
	interrupt := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	for _, key := range []tea.KeyPressMsg{keyPress('q'), interrupt} {
		for _, open := range []task{nil, &actionMenu{entries: []actionEntry{{label: "One"}}}, &editorState{}} {
			m := slotModel()
			m.task = open
			m, command := m.updateKey(key)
			if command == nil {
				t.Fatalf("%s did not quit with %T open", key, open)
			}
			if _, quit := command().(tea.QuitMsg); !quit || m.ctx.Err() == nil {
				t.Errorf("%s with %T open: quit %t, requests stopped: %v", key, open, quit, m.ctx.Err())
			}
		}
	}
	m := sendAll(slotModel(), keyPress('/'), keyPress('q'))
	if m.overviewFilter.Value() != "q" || m.quitting {
		t.Errorf("q in the filter: value %q, quitting %t", m.overviewFilter.Value(), m.quitting)
	}
}

func TestInputClearsFeedbackSoHintsReturn(t *testing.T) {
	t.Parallel()
	for name, message := range map[string]tea.Msg{
		"key":   tea.KeyPressMsg{Code: 'j', Text: "j"},
		"click": tea.MouseClickMsg{Button: tea.MouseLeft},
	} {
		model := New(context.Background(), &fakeClient{}, Options{})
		model.feedback = footerNote{text: "Configuration saved", role: roleSuccess}
		updated, _ := model.Update(message)
		if got := updated.(Model).feedback.text; got != "" {
			t.Errorf("%s kept feedback %q", name, got)
		}
	}
}

// Behind "Terminal too small" keys still paused and moved folders.
func TestKeysWaitWhileTheTerminalIsTooSmall(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.width, m.height = 50, 12
	m = sendAll(m, keyPress('p'), keyPress('j'))
	if m.operation != "" || m.folderID != "docs" {
		t.Fatalf("keys acted behind the notice: operation %q, folder %q", m.operation, m.folderID)
	}
	if next, _ := m.Update(keyPress('q')); !next.(Model).quitting {
		t.Fatal("q did not quit in a small terminal")
	}
}

func TestOverviewFilterAndSpatialNavigation(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.updatedAt = time.Now()
	model.snapshot.Config.Folders = []syncthing.Folder{
		{ID: "alpha", Label: "Alpha"},
		{ID: "beta", Label: "Beta"},
	}
	model.snapshot.Config.Devices = []syncthing.Device{
		{DeviceID: "LOCAL", Name: "Local"},
		{DeviceID: "REMOTE", Name: "Remote"},
	}
	model.snapshot.System.MyID = "LOCAL"
	model.keepSelections()

	updated, _ := model.updateKey(keyPress('l'))
	model = updated
	if model.focus != devicesFocus {
		t.Fatal("horizontal navigation did not select devices")
	}
	updated, _ = model.updateKey(keyPress('h'))
	model = updated
	if model.focus != foldersFocus {
		t.Fatal("horizontal navigation did not return to folders")
	}

	updated, _ = model.updateKey(keyPress('/'))
	model = updated
	updated, _ = model.updateKey(keyPress('b'))
	model = updated
	filtered := model.filteredFolders()
	if len(filtered) != 1 || filtered[0].ID != "beta" {
		t.Fatalf("filtered folders = %#v", filtered)
	}
	if model.folderID != "beta" {
		t.Fatalf("selected folder = %q", model.folderID)
	}

}

func TestTabCyclesMainWorkspaces(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.updatedAt = time.Now()
	model.loading = false
	updated, _ := model.updateKey(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	model = updated
	if model.activeTab != conflictsTab {
		t.Fatalf("tab selected workspace %d", model.activeTab)
	}
	updated, _ = model.updateKey(tea.KeyPressMsg(tea.Key{
		Code: tea.KeyTab, Mod: tea.ModShift,
	}))
	if updated.activeTab != overviewTab {
		t.Fatalf("shift-tab selected workspace %d", updated.activeTab)
	}
}

// Pasted text goes into the focused input and never acts as a key, also when
// it reads like one. Without an input nothing happens.
func TestPasteGoesIntoTheFocusedInput(t *testing.T) {
	t.Parallel()
	paste := func(m Model, text string) Model { return sendAll(m, tea.PasteMsg{Content: text}) }
	for _, test := range []struct {
		kind       fieldKind
		value      any
		text, want string
	}{
		{fieldText, "", "ABC-DEF\n", "ABC-DEF"},
		{fieldText, "", "one\ntwo", "one two"},
		{fieldText, "", "ctrl+s", "ctrl+s"},
		{fieldText, "", "esc", "esc"},
		{fieldPassword, secretPlaceholder, "new secret\r\n", "new secret"},
		{fieldMultiline, []any{}, "*.tmp\n/build\n", "*.tmp\n/build\n"},
	} {
		m := slotModel()
		field := newFormField(fieldSpec{path: "x", kind: test.kind}, test.value, true)
		m.task = &editorState{form: &formState{tabs: []formTab{{fields: []*formField{field}}}}}
		m = paste(m, "too early")
		m = paste(sendAll(m, tea.KeyPressMsg{Code: tea.KeyEnter}), test.text)
		if m.editor() == nil || m.editor().saving || !m.textInputFocused() {
			t.Fatalf("pasting %q acted as a key", test.text)
		}
		got := field.input.Value()
		if test.kind == fieldMultiline {
			got = field.area.Value()
		}
		if got != test.want || !field.changed {
			t.Errorf("kind %d: pasted %q, got %q", test.kind, test.text, got)
		}
	}
	m := paste(sendAll(slotModel(), keyPress('/')), "no such folder\n")
	if got := m.overviewFilter.Value(); got != "no such folder" || m.folderID != "" {
		t.Errorf("folder filter %q, selected %q", got, m.folderID)
	}
	m = slotModel()
	m.task = &versionsState{folderID: "docs", filter: textinput.New()}
	if m = paste(sendAll(m, keyPress('/')), "report\n"); m.versions().filter.Value() != "report" {
		t.Errorf("versions filter %q", m.versions().filter.Value())
	}
}

// Quitting cancels every request, so a conflict restore was cut off between
// the file and the scan, without a word about the file.
func TestQuitWaitsForAConflictRestore(t *testing.T) {
	t.Parallel()
	m := conflictModel(conflictdomain.Group{ID: "one", Path: "one.txt", Copies: []conflictdomain.File{conflictCopy("one.copy.txt")}})
	m, _ = m.restoreConflictAction("one", "one.copy.txt")
	for _, key := range []tea.KeyPressMsg{keyPress('q'), {Code: 'c', Mod: tea.ModCtrl}} {
		if next, _ := m.updateKey(key); next.quitting || next.ctx.Err() != nil || next.feedback.text == "" {
			t.Errorf("%s: quitting %t, requests stopped: %v, says %q", key, next.quitting, next.ctx.Err(), next.feedback.text)
		}
	}
}
