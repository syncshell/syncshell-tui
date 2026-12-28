// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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
		icons, fonts := DetectIcons(func(key string) string { return test.env[key] })
		m := New(t.Context(), &fakeClient{}, Options{Icons: icons, IconsAuto: true})
		if fonts && test.font {
			m = sendAll(m, nerdFontMsg{true})
		}
		if m.icons.profile != test.want {
			t.Errorf("%s: %s, want %s", name, m.icons.profile, test.want)
		}
	}
}

// The start waited 300 ms for the list of all fonts.
func TestLookingForAFontDoesNotHoldUpTheStart(t *testing.T) {
	t.Parallel()
	asked := false
	m := New(t.Context(), &fakeClient{}, Options{Icons: IconUnicode, IconsAuto: true, FindFont: func(context.Context) bool { asked = true; return true }})
	if command := m.Init(); command == nil || asked {
		t.Errorf("looked for a font before the first screen: %v", asked)
	}
	// The first time nothing is known, so the search does not wait either.
	if found, ok := m.findFontCmd()().(nerdFontMsg); !ok || !found.found {
		t.Error("the first start does not look at once")
	}
	path := filepath.Join(t.TempDir(), "state.json")
	start := func() Model {
		return New(t.Context(), &fakeClient{}, Options{Icons: IconUnicode, IconsAuto: true, Memory: path, FindFont: func(context.Context) bool { return true }})
	}
	if first := start(); first.icons.profile != IconUnicode || sendAll(first, nerdFontMsg{true}).icons.profile != IconNerd {
		t.Error("the first start does not take the font once it is found")
	}
	if next := start(); next.icons.profile != IconNerd || sendAll(next, nerdFontMsg{false}).icons.profile != IconUnicode {
		t.Error("the next start does not begin with the icons, or keeps them without the font")
	}
	m.iconsAuto = false // chosen in the menu meanwhile
	if m = sendAll(m, nerdFontMsg{true}); m.icons.profile != IconUnicode {
		t.Error("the font replaced the icons that were chosen")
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
	if m.icons.profile != IconNerd && !m.iconsFound {
		t.Errorf("no way back to the detected icons, but %s", m.icons.profile)
	}
	for range 4 { // also back to the detected ones, whatever this terminal has
		before := m.iconsLabel()
		if m, _ = m.dispatchAction(actionEntry{kind: actionIcons}); m.iconsLabel() == before || !strings.Contains(screen(m), "Icons: "+m.iconsLabel()) {
			t.Errorf("%s after %s, screen:\n%s", m.iconsLabel(), before, screen(m))
		}
	}
}

// Noto Sans Mono, the usual font of KDE and Arch, draws these too far right, and
// U+2225 is an empty box in Hack, Ubuntu Mono and Liberation Mono.
func TestPlainSymbolsSitInTheirCell(t *testing.T) {
	t.Parallel()
	for name, icon := range iconRegistry {
		if strings.ContainsAny(icon.unicode, "▶▷▽◆◇△⊗⊕▦▩▣∥⇔") {
			t.Errorf("%s is %s", name, icon.unicode)
		}
		if ansi.StringWidth(icon.ascii) != 1 || icon.ascii[0] > 126 {
			t.Errorf("%s is %q in ASCII", name, icon.ascii)
		}
	}
}
