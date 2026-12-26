// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// A click on a checkbox ends the editing of another field. The form took no
// more keys, as if the checkbox were being edited.
func TestClickOnACheckboxEndsEditing(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder},
		`{"id":"folder","path":"/data","rescanIntervalS":60,"fsWatcherEnabled":true}`, formContext{})
	form.selectTab("Advanced")
	row := func(path string) int {
		return slices.IndexFunc(form.activeFields(), func(field *formField) bool { return field.spec.path == path })
	}
	interval, watcher := row("rescanIntervalS"), row("fsWatcherEnabled")
	form.click(4, interval+2, 40)
	if !form.inputFocused() {
		t.Fatal("the click did not start editing the interval")
	}
	form.click(4, watcher+2, 40)
	if form.editing || form.activeFields()[interval].input.Focused() || form.activeFields()[watcher].boolValue {
		t.Fatalf("after a click on the checkbox: editing %v, checked %v", form.editing, form.activeFields()[watcher].boolValue)
	}
	form.update(keyPress('j'))
	if form.selected == watcher {
		t.Fatal("the form takes no more keys")
	}
}

// In a small terminal the lower fields of a long form could not be seen, and
// were changed blind. The form now moves with the selection, and a click hits
// the field that is shown there.
func TestLongFormShowsTheSelectedField(t *testing.T) {
	t.Parallel()
	for _, height := range []int{5, 7, 12, 40} {
		form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{"id":"docs","path":"/data"}`, formContext{})
		form.selectTab("Advanced")
		fields := form.activeFields()
		for index, field := range fields {
			form.selected = index
			lines := strings.Split(ansi.Strip(form.view(newStyleSet(palette{}), 80, height)), "\n")
			if len(lines) != height {
				t.Fatalf("%d rows, want %d", len(lines), height)
			}
			row := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, "▸ "+field.spec.label) })
			if row < 0 {
				t.Fatalf("height %d: %q is selected but not shown:\n%s", height, field.spec.label, strings.Join(lines, "\n"))
			}
			if help := field.spec.help; help != "" && !strings.Contains(strings.Join(lines, "\n"), help[:20]) {
				t.Errorf("height %d: the help of %q is not shown", height, field.spec.label)
			}
			visible, start := form.visibleFields(height)
			if above, below := lines[1] == fitCell("  ...", 80), slices.Contains(lines[2:], fitCell("  ...", 80)); above != (start > 0) || below != (start+len(visible) < len(fields)) {
				t.Errorf("height %d, %q: says more above %t, below %t; first shown %d of %d", height, field.spec.label, above, below, start, len(fields))
			}
			// Every shown row is hit by a click on it, and nothing else is.
			for y := 2; y < height+3; y++ {
				form.selected, form.editing = index, false
				form.click(4, y, height)
				want := index
				if y-2 < len(visible) {
					want = start + y - 2
				}
				if form.selected != want {
					t.Fatalf("height %d: a click on row %d selects %d, want %d", height, y, form.selected, want)
				}
			}
			form.editing = false
		}
	}
}
