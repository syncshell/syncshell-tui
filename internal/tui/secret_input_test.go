// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

func secretField(kind fieldKind) (*formState, *formField) {
	field := &formField{spec: fieldSpec{kind: kind}, input: textinput.New(), boolValue: true}
	field.input.SetValue(secretPlaceholder)
	field.input.Focus()
	return &formState{editing: true}, field
}

// Typing into a hidden password appended to "[unchanged]", and Syncthing got
// "[unchanged]second" as the new encryption password.
func TestTypingReplacesAHiddenSecret(t *testing.T) {
	t.Parallel()
	for _, kind := range []fieldKind{fieldPassword, fieldMembership, fieldFolderMembership} {
		form, field := secretField(kind)
		for _, key := range []tea.KeyPressMsg{keyPress('n'), keyPress('e'), keyPress('w')} {
			form.updateEditing(field, key)
		}
		if got := field.input.Value(); got != "new" {
			t.Errorf("kind %d: typed into a hidden secret, value %q", kind, got)
		}
		form, field = secretField(kind)
		form.updateEditing(field, tea.KeyPressMsg{Code: tea.KeyBackspace})
		if got := field.input.Value(); got != "" {
			t.Errorf("kind %d: deleting from a hidden secret left %q", kind, got)
		}
		form, field = secretField(kind)
		form.updateEditing(field, tea.KeyPressMsg{Code: tea.KeyEscape})
		if got := field.input.Value(); got != secretPlaceholder {
			t.Errorf("kind %d: leaving without typing changed it to %q", kind, got)
		}
	}
}
