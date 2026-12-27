// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestIconsFollowWhatTheTerminalCanShow(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		env  map[string]string
		font bool
		want IconProfile
	}{
		"ghostty":             {map[string]string{"TERM_PROGRAM": "ghostty"}, false, IconNerd},
		"ghostty over ssh":    {map[string]string{"TERM": "xterm-ghostty", "SSH_CONNECTION": "x"}, false, IconNerd},
		"wezterm":             {map[string]string{"TERM_PROGRAM": "WezTerm"}, false, IconNerd},
		"other with font":     {map[string]string{"TERM": "foot"}, true, IconNerd},
		"other without":       {map[string]string{"TERM": "foot"}, false, IconUnicode},
		"font on the server":  {map[string]string{"TERM": "foot", "SSH_CONNECTION": "x"}, true, IconUnicode},
		"tmux from ghostty":   {map[string]string{"TERM_PROGRAM": "ghostty", "TMUX": "x"}, false, IconUnicode},
		"tmux with font":      {map[string]string{"TMUX": "x"}, true, IconNerd},
		"console with font":   {map[string]string{"TERM": "linux"}, true, IconUnicode},
		"old xterm with font": {map[string]string{"TERM": "xterm", "XTERM_VERSION": "XTerm(390)"}, true, IconUnicode},
	} {
		if got := DetectIcons(func(key string) string { return test.env[key] }, func() bool { return test.font }); got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
}

func TestTerminalThatNamesItselfGetsItsIcons(t *testing.T) {
	t.Parallel()
	for terminal, want := range map[string]IconProfile{
		"ghostty 1.4.0": IconNerd, "WezTerm 20260101": IconNerd, "kitty(0.46.2)": IconNerd,
		"kitty(0.35.2)": IconUnicode, "tmux 3.8": IconUnicode, "XTerm(390)": IconUnicode, "": IconUnicode,
	} {
		m := New(t.Context(), &fakeClient{}, Options{Icons: IconUnicode, IconsAuto: true})
		if m = sendAll(m, tea.TerminalVersionMsg{Name: terminal}); m.icons.profile != want {
			t.Errorf("%q: %s, want %s", terminal, m.icons.profile, want)
		}
		asked := New(t.Context(), &fakeClient{}, Options{Icons: IconUnicode})
		if asked = sendAll(asked, tea.TerminalVersionMsg{Name: terminal}); asked.icons.profile != IconUnicode {
			t.Errorf("%q replaced the icons that were asked for", terminal)
		}
	}
}

func TestIconsCanBeSwitchedWhenTheyShowAsBoxes(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.icons = newIconSet(IconNerd)
	m, _ = m.dispatchAction(actionEntry{kind: actionIcons})
	if m.icons.profile != IconUnicode || !strings.Contains(screen(m), "-icons unicode") {
		t.Errorf("icons %s, screen:\n%s", m.icons.profile, screen(m))
	}
}
