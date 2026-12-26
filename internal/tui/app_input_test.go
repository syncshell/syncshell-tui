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

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestInterruptQuitsWhileMenuIsOpen(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.task = &actionMenu{title: "Actions", entries: []actionEntry{{label: "One"}}}
	updated, command := model.updateKey(tea.KeyPressMsg(tea.Key{
		Code: 'c', Mod: tea.ModCtrl,
	}))
	if command == nil {
		t.Fatal("interrupt did not return a quit command")
	}
	if _, ok := command().(tea.QuitMsg); !ok {
		t.Fatal("interrupt command did not quit")
	}
	if updated.ctx.Err() == nil {
		t.Fatal("interrupt did not cancel network context")
	}
}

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

func TestQuitKeyLeavesWithoutUnsavedChanges(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.task = &editorState{}
	_, command := model.updateKey(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if command == nil {
		t.Fatal("q did not quit a clean editor")
	}
	if _, ok := command().(tea.QuitMsg); !ok {
		t.Fatal("q did not return the quit command")
	}
}

func TestQQuitsOutsideTextAndTypesInsideFilter(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.task = &actionMenu{title: "Actions", entries: []actionEntry{{label: "One"}}}
	updated, command := model.updateKey(keyPress('q'))
	if command == nil {
		t.Fatal("q did not quit from an action menu")
	}
	if _, ok := command().(tea.QuitMsg); !ok {
		t.Fatal("q did not return a quit message")
	}
	if updated.ctx.Err() == nil {
		t.Fatal("q did not cancel the application context")
	}

	model = New(context.Background(), &fakeClient{}, Options{})
	model.activeTab = overviewTab
	model.overviewFilter.Focus()
	updated, _ = model.updateKey(keyPress('q'))
	model = updated
	if model.overviewFilter.Value() != "q" || model.ctx.Err() != nil {
		t.Fatalf("filter q state = value %q, error %v", model.overviewFilter.Value(), model.ctx.Err())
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

// A-04: behind "Terminal too small" keys still paused and moved folders.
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
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.link = linkOnline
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

	model.overviewFilter.Blur()
	model.region = focusTabs
	updated, _ = model.updateKey(keyPress('l'))
	if updated.activeTab != conflictsTab {
		t.Fatal("horizontal tab navigation did not select conflicts")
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
