// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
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
// ever saved.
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

// The ignore editor opened at line 1 with the cursor behind line 14,
// so typing went where nobody looked; in a small terminal lines beyond the
// shown ones were typed blind.
func TestTextAreaShowsWhereTypingGoes(t *testing.T) {
	t.Parallel()
	patterns := make([]any, 14)
	for index := range patterns {
		patterns[index] = fmt.Sprintf("pattern-%02d", index+1)
	}
	for _, size := range [][2]int{{120, 40}, {60, 16}} {
		field := newFormField(fieldSpec{path: "ignore", label: "Ignore patterns", kind: fieldMultiline}, patterns, true)
		form := &formState{tabs: []formTab{{name: "Ignore Patterns", fields: []*formField{field}}}, editing: true}
		form.resize(max(24, size[0]-4), max(5, size[1]-9))
		field.focusArea()
		view := ansi.Strip(form.view(newStyleSet(palette{}), size[0]-2, max(5, size[1]-9)))
		if !strings.Contains(view, "pattern-14") {
			t.Errorf("%dx%d: the line with the cursor is not shown:\n%s", size[0], size[1], view)
		}
	}
}

// The line being typed was black on black in a white terminal.
func TestTextAreaSetsNoColors(t *testing.T) {
	t.Parallel()
	field := newFormField(fieldSpec{path: "ignore", kind: fieldMultiline}, []any{"*.tmp", "/build"}, true)
	field.focusArea()
	if view := field.area.View(); regexp.MustCompile(`\x1b\[[0-9;]*[34][0-9][0-9;]*m`).MatchString(view) {
		t.Errorf("the text area has its own colors: %q", view)
	}
}

// Texts that Syncthing leaves out or sends as null showed as "<nil>", and null
// made an untouched form ask whether to discard changes.
func TestMissingValuesShowAsEmpty(t *testing.T) {
	t.Parallel()
	for _, document := range []string{`{"id":"docs","path":"/data"}`, `{"id":"docs","path":"/data","label":null,"fsWatcherEnabled":null,"order":null,"rescanIntervalS":null}`} {
		form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, document, formContext{})
		for _, tab := range form.tabs {
			for _, field := range tab.fields {
				if strings.Contains(field.displayValue(), "nil") {
					t.Errorf("%s: %s shows %q", document, field.spec.label, field.displayValue())
				}
			}
		}
		if form.dirty() {
			t.Errorf("%s: an untouched form counts as changed", document)
		}
		label := findFormField(t, form, "label")
		label.input.SetValue("Docs")
		label.changed = true
		if saved, err := form.document(); err != nil || !strings.Contains(string(saved), `"label":"Docs"`) {
			t.Errorf("%s: saved as %s, %v", document, saved, err)
		}
	}
}
