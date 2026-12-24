// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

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
