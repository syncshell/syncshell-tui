// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// A click on a checkbox ends the editing of another field. The form took no
// more keys, as if the checkbox were being edited.
func TestClickOnACheckboxEndsEditing(t *testing.T) {
	t.Parallel()
	form, err := newDocumentForm(editorState{resourceKind: syncthing.ResourceFolder},
		json.RawMessage(`{"id":"folder","path":"/data","rescanIntervalS":60,"fsWatcherEnabled":true}`), formContext{})
	if err != nil {
		t.Fatal(err)
	}
	form.selectTab("Advanced")
	row := func(path string) int {
		return slices.IndexFunc(form.activeFields(), func(field *formField) bool { return field.spec.path == path })
	}
	interval, watcher := row("rescanIntervalS"), row("fsWatcherEnabled")
	form.click(4, interval+2)
	if !form.inputFocused() {
		t.Fatal("the click did not start editing the interval")
	}
	form.click(4, watcher+2)
	if form.editing || form.activeFields()[interval].input.Focused() || form.activeFields()[watcher].boolValue {
		t.Fatalf("after a click on the checkbox: editing %v, checked %v", form.editing, form.activeFields()[watcher].boolValue)
	}
	form.update(keyPress('j'))
	if form.selected == watcher {
		t.Fatal("the form takes no more keys")
	}
}
