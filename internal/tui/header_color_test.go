// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

// reverse matches an SGR sequence that turns on reverse video.
var reverse = regexp.MustCompile(`\x1b\[(?:[0-9;]*;)?7(?:;[0-9;]*)?m`)

// Without colors all tabs were only bold, so the active one could not be seen.
func TestActiveTabStaysVisibleWithoutColors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		profile colorprofile.Profile
		reverse bool
	}{
		{colorprofile.ASCII, true},
		{colorprofile.NoTTY, true},
		{colorprofile.ANSI, false},
		{colorprofile.TrueColor, false},
	} {
		model := New(context.Background(), &fakeClient{}, Options{})
		next, _ := model.Update(tea.ColorProfileMsg{Profile: test.profile})
		model = next.(Model)
		active := model.tabLabel(" OVERVIEW ", true)
		inactive := model.tabLabel(" NOTIFICATIONS ", false)
		if reverse.MatchString(active) != test.reverse || reverse.MatchString(inactive) {
			t.Errorf("%v: active %q, inactive %q", test.profile, active, inactive)
		}
		if !strings.Contains(active, "OVERVIEW") {
			t.Errorf("%v: label lost: %q", test.profile, active)
		}
	}
}

// Text in fixed white was invisible on a white terminal.
func TestTerminalThemeKeepsTheTerminalsTextColor(t *testing.T) {
	t.Parallel()
	if got := newStyleSet(nativePalette(), false).text.Render("Folders"); got != "Folders" {
		t.Errorf("text is colored: %q", got)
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
