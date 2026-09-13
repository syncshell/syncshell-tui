// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	red, green, blue, _ := definition.palette.warning.RGBA()
	if definition.label != "Test theme" || red>>8 != 0xff ||
		green>>8 != 0xcc || blue>>8 != 0x33 {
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
	catalog := &ThemeCatalog{stockDir: stock, userDir: user, omarchy: true}
	choices := catalog.discoverChoices()
	var labels []string
	for _, choice := range choices {
		labels = append(labels, choice.Label)
	}
	joined := strings.Join(labels, ",")
	for _, wanted := range []string{
		"Follow terminal / Omarchy", "Terminal palette", "Custom", "Nord",
	} {
		if !strings.Contains(joined, wanted) {
			t.Fatalf("choices = %#v", choices)
		}
	}
}

func TestOmarchyOSDetection(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(path, []byte("NAME=Omarchy\nID=omarchy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isOmarchyOS(path) {
		t.Fatal("Omarchy ID was not detected")
	}
}

func TestCanonicalThemeAliasesFollowOmarchy(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"", "auto", "system", "omarchy"} {
		if got := canonicalThemeID(value); got != ThemeAuto {
			t.Errorf("canonicalThemeID(%q) = %q", value, got)
		}
	}
}

func TestThemeCatalogRejectsPathTraversal(t *testing.T) {
	t.Parallel()
	catalog := &ThemeCatalog{stockDir: t.TempDir(), userDir: t.TempDir()}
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
	catalog := &ThemeCatalog{stockDir: stock}
	for _, choice := range catalog.discoverChoices() {
		if choice.ID == ThemeAuto || choice.ID == ThemeTerminal {
			continue
		}
		choice := choice
		t.Run(choice.ID, func(t *testing.T) {
			t.Parallel()
			if _, err := catalog.load(choice.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}
