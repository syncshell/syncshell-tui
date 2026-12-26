// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

const testThemeColors = `mode = "dark"
background = "#101010"
foreground = "#eeeeee"
bright_foreground = "#ffffff"
muted = "#555555"
accent = "#3366ff"
selection = "#303040"
red = "#ff3333"
yellow = "#ffcc33"
green = "#33cc66"
cyan = "#33cccc"
magenta = "#cc66cc"
`

func TestLoadOmarchyThemePalette(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "colors.toml")
	if err := os.WriteFile(path, []byte(testThemeColors), 0o600); err != nil {
		t.Fatal(err)
	}
	definition, err := loadThemeFile(path, "test-theme")
	if err != nil {
		t.Fatal(err)
	}
	red, green, blue, _ := definition.file.palette(colorprofile.TrueColor).warning.RGBA()
	if definition.label != "Test theme" || red>>8 != 0xff ||
		green>>8 != 0xcc || blue>>8 != 0x33 || !definition.file.paint {
		t.Fatalf("theme = %#v", definition)
	}
}

func TestThemeCatalogDiscoversStockAndUserThemes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	stock := filepath.Join(root, "stock")
	user := filepath.Join(root, "user")
	for _, path := range []string{
		filepath.Join(stock, "nord", "colors.toml"),
		filepath.Join(user, "custom", "colors.toml"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(testThemeColors), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	catalog := &ThemeCatalog{themeDirs: []string{stock, user}}
	choices := catalog.discoverChoices()
	var labels []string
	for _, choice := range choices {
		labels = append(labels, choice.Label)
	}
	joined := strings.Join(labels, ",")
	for _, wanted := range []string{
		"Follow terminal", "Custom", "Nord",
	} {
		if !strings.Contains(joined, wanted) {
			t.Fatalf("choices = %#v", choices)
		}
	}
}

func TestAutoThemeReportsOmarchyNameWithoutOSDetection(t *testing.T) {
	t.Parallel()
	current := t.TempDir()
	if err := os.WriteFile(filepath.Join(current, "theme.name"),
		[]byte("catppuccin-latte\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	definition := (&ThemeCatalog{currentDir: current}).automaticTheme()
	if definition.label != "Follow terminal (Omarchy: Catppuccin latte)" ||
		definition.file != nil {
		t.Fatalf("automatic theme = %#v", definition)
	}
}

func TestCanonicalThemeSelectionHasOneAutomaticPath(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"", "auto"} {
		if got := canonicalThemeID(value); got != ThemeAuto {
			t.Errorf("canonicalThemeID(%q) = %q", value, got)
		}
	}
	for _, value := range []string{"system", "omarchy", "terminal"} {
		if got := canonicalThemeID(value); got != value {
			t.Errorf("canonicalThemeID(%q) = %q", value, got)
		}
	}
}

func TestThemeCatalogRejectsPathTraversal(t *testing.T) {
	t.Parallel()
	catalog := &ThemeCatalog{themeDirs: []string{t.TempDir()}}
	for _, value := range []string{"../nord", "/tmp/theme", `.\theme`} {
		if _, err := catalog.load(value); err == nil {
			t.Errorf("theme %q was accepted", value)
		}
	}
}

func TestShippedOmarchyThemesParse(t *testing.T) {
	t.Parallel()
	const stock = "/usr/share/omarchy/themes"
	if _, err := os.Stat(stock); err != nil {
		t.Skip("Omarchy themes are not installed")
	}
	catalog := &ThemeCatalog{themeDirs: []string{stock}}
	for _, choice := range catalog.discoverChoices() {
		if choice.ID == ThemeAuto || choice.ID == ThemeDark || choice.ID == ThemeLight {
			continue
		}
		choice := choice
		t.Run(choice.ID, func(t *testing.T) {
			t.Parallel()
			definition, err := catalog.load(choice.ID)
			if err != nil {
				t.Fatal(err)
			}
			model := New(t.Context(), &fakeClient{}, Options{Themes: &ThemeCatalog{
				active: definition,
			}})
			model, _ = model.update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
			model.width, model.height = 120, 40
			content := model.View().Content
			assertFrameGeometry(t, content, 120, 40)
			assertBackgroundContinuity(t, content, model.styles.painted)
		})
	}
}

func TestPortableThemeOverridesOmarchyTheme(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	omarchy := filepath.Join(root, "omarchy")
	portable := filepath.Join(root, "syncshell")
	for directory, warning := range map[string]string{
		omarchy: "#111111", portable: "#abcdef",
	} {
		path := filepath.Join(directory, "shared", "colors.toml")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		content := strings.Replace(testThemeColors, "#ffcc33", warning, 1)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	definition, err := (&ThemeCatalog{
		themeDirs: []string{omarchy, portable},
	}).load("shared")
	if err != nil {
		t.Fatal(err)
	}
	red, green, blue, _ := definition.file.ansi[slotYellow].RGBA()
	if red>>8 != 0xab || green>>8 != 0xcd || blue>>8 != 0xef {
		t.Fatalf("warning color = %02x%02x%02x", red>>8, green>>8, blue>>8)
	}
}
