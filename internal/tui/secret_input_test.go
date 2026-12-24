// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"strings"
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
		for _, move := range []rune{0, tea.KeyLeft, tea.KeyHome} {
			form, field := secretField(kind)
			for _, key := range []tea.KeyPressMsg{{Code: move}, keyPress('n'), keyPress('e'), keyPress('w')} {
				form.updateEditing(field, key)
			}
			if got := field.input.Value(); got != "new" {
				t.Errorf("kind %d: typed into a hidden secret after key %d, value %q", kind, move, got)
			}
		}
		form, field := secretField(kind)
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

// A password typed for the first time showed as "[unchanged]" before it was
// ever saved (B-10).
func TestNewSecretIsShownAsChanged(t *testing.T) {
	t.Parallel()
	for _, kind := range []fieldKind{fieldPassword, fieldMembership} {
		_, field := secretField(kind)
		if !strings.Contains(field.displayValue(), secretPlaceholder) {
			t.Errorf("kind %d: saved secret shown as %q", kind, field.displayValue())
		}
		field.input.SetValue("new")
		if shown := field.displayValue(); strings.Contains(shown, secretPlaceholder) || !strings.Contains(shown, "[changed]") {
			t.Errorf("kind %d: new secret shown as %q", kind, shown)
		}
	}
}
