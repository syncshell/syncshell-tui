// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func settingsFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tui.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The file is read in a small window, too, and what it says is what holds
// without it.
func TestDefaultSettings(t *testing.T) {
	t.Parallel()
	got, problems := ReadSettings(settingsFile(t, DefaultSettings))
	if !reflect.DeepEqual(got, defaultSettings()) || problems != nil {
		t.Errorf("%+v, problems %q", got, problems)
	}
	columns := map[int]bool{}
	for line := range strings.Lines(DefaultSettings) {
		if line = strings.TrimSuffix(line, "\n"); len(line) >= 80 {
			t.Errorf("%d columns: %s", len(line), line)
		}
		if setting, _, ok := strings.Cut(line, "#"); ok && setting != "" {
			columns[len(setting)] = true
		} else if line != "" && !ok {
			t.Errorf("not explained: %s", line)
		}
	}
	if len(columns) != 1 {
		t.Errorf("the explanations start in %d columns", len(columns))
	}
}

func TestSettingsWithMistakes(t *testing.T) {
	t.Parallel()
	usual := defaultSettings()
	for text, test := range map[string]struct {
		change  func(*Settings)
		problem string
	}{
		"":                          {func(*Settings) {}, ""},
		"intro = false\nsplit = 30": {func(s *Settings) { s.Intro, s.Split = false, 30 }, ""},
		"intro = flase\n":           {func(*Settings) {}, "line 1"},
		"intro = \"no\"\nsplit = 9\nmouse = false": {func(s *Settings) { s.Mouse = false },
			"intro is not true or false; split is not between 20 and 80"},
		"icons = \"emoji\"\ncolour = 1":      {func(*Settings) {}, "colour is unknown; icons is not auto, nerd, unicode or ascii"},
		"views = [\"devices\", \"devices\"]": {func(s *Settings) { s.Views = []string{"devices", "files", "folders"} }, ""},
		"tabs = [\"conflicts\", \"home\"]": {func(s *Settings) { s.Tabs = []string{"conflicts", "overview", "notifications"} },
			"tabs is not a list of overview, notifications, conflicts"},
		// Whoever wants no changes gets none, however the file is broken.
		"read_only = \"yes\"":         {func(s *Settings) { s.ReadOnly = true }, "read_only is not true or false"},
		"read_only = true\nintro = x": {func(s *Settings) { s.ReadOnly = true }, "line 2"},
	} {
		want := usual
		test.change(&want)
		got, problems := ReadSettings(settingsFile(t, text))
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v, want %+v", text, got, want)
		}
		if all := strings.Join(problems, "; "); !strings.Contains(all, test.problem) || test.problem == "" && all != "" {
			t.Errorf("%q: problems %q, want %q", text, all, test.problem)
		}
	}
	if got, problems := ReadSettings(filepath.Join(t.TempDir(), "none")); !reflect.DeepEqual(got, usual) || problems != nil {
		t.Errorf("without a file: %+v, problems %q", got, problems)
	}
}

func TestOwnOrderOfTabsAndViews(t *testing.T) {
	t.Parallel()
	settings := defaultSettings()
	settings.Tabs, settings.Views = []string{"conflicts", "overview"}, []string{"devices", "files"}
	m := New(t.Context(), &fakeClient{}, Options{Settings: settings})
	if m.activeTab != conflictsTab || m.focus != devicesFocus {
		t.Fatalf("starts in tab %d, view %d", m.activeTab, m.focus)
	}
	m.width, m.height, m.updatedAt = 140, 40, m.updatedAt.AddDate(2026, 0, 0)
	shown := ansi.Strip(m.tabsView(140))
	var at []int
	for _, name := range []string{"CONFLICTS", "OVERVIEW", "NOTIFICATIONS"} {
		at = append(at, strings.Index(shown, name))
	}
	if !slices.IsSorted(at) || at[0] < 0 {
		t.Errorf("tabs %q", shown)
	}
	for key, want := range map[string]int{"1": conflictsTab, "2": overviewTab, "3": notificationsTab} {
		if next, _ := m.updateMainKey(key); next.activeTab != want {
			t.Errorf("%s leads to tab %d, want %d", key, next.activeTab, want)
		}
	}
	m.activeTab = overviewTab
	for _, want := range []int{filesFocus, foldersFocus, devicesFocus} {
		if m = m.nextView(1); m.focus != want {
			t.Errorf("view %d, want %d", m.focus, want)
		}
	}
}

// The menu's choice holds until the file says something else.
func TestMenuChoiceIsRemembered(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "state.json")
	settings := defaultSettings()
	m := New(t.Context(), &fakeClient{}, Options{Settings: settings, Memory: path})
	m.choose("theme", "nord", settings.Theme)
	for file, want := range map[string]string{"auto": "nord", "dark": "dark"} {
		if got := readMemory(path).choice("theme", file); got != want {
			t.Errorf("%s with %q in the file, want %s", got, file, want)
		}
	}
	if got := readMemory(path).choice("icons", "auto"); got != "auto" {
		t.Errorf("icons %s, though nobody chose any", got)
	}
}

func TestReadOnlyStartsNothing(t *testing.T) {
	t.Parallel()
	settings := defaultSettings()
	settings.ReadOnly = true
	started := false
	m := NewFirstStart(t.Context(), FirstStart{Installed: true, Start: func() error { started = true; return nil }}, Options{Settings: settings})
	m, command := m.updateFirstStartKey("s")
	if command != nil || started || m.first.phase != firstStartError {
		t.Error("Syncthing was started")
	}
}
