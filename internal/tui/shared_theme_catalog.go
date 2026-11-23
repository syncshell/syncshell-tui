// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	ThemeAuto = "auto"
)

// ThemeReloadMsg requests a reload of the active system-following palette.
type ThemeReloadMsg struct{}

// ThemeChoice is one selectable TUI palette.
type ThemeChoice struct {
	ID    string
	Label string
}

type resolvedTheme struct {
	id              string
	label           string
	palette         palette
	paintBackground bool
}

// ThemeCatalog resolves terminal-owned and file-owned palettes.
type ThemeCatalog struct {
	selection  string
	active     resolvedTheme
	currentDir string
	themeDirs  []string
	choices    []ThemeChoice
}

// NewThemeCatalog discovers available themes and resolves the initial choice.
func NewThemeCatalog(selection string) (*ThemeCatalog, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home directory: %w", err)
	}
	stateHome := os.Getenv("XDG_STATE_HOME")
	if stateHome == "" {
		stateHome = filepath.Join(home, ".local", "state")
	}
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(home, ".config")
	}
	omarchyRoot := os.Getenv("OMARCHY_PATH")
	if omarchyRoot == "" {
		omarchyRoot = "/usr/share/omarchy"
	}
	catalog := &ThemeCatalog{
		currentDir: filepath.Join(stateHome, "omarchy", "current"),
		themeDirs: []string{
			filepath.Join(omarchyRoot, "themes"),
			filepath.Join(configHome, "omarchy", "themes"),
			filepath.Join(configHome, "syncshell", "themes"),
		},
	}
	catalog.choices = catalog.discoverChoices()
	if strings.TrimSpace(selection) == "" {
		selection = ThemeAuto
	}
	definition, err := catalog.load(selection)
	if err != nil {
		return nil, err
	}
	catalog.selection = canonicalThemeID(selection)
	catalog.active = definition
	return catalog, nil
}

// Selection returns the configured theme mode or fixed theme slug.
func (c *ThemeCatalog) Selection() string {
	if c == nil {
		return ThemeAuto
	}
	return c.selection
}

// ActiveLabel returns the palette currently applied to the TUI.
func (c *ThemeCatalog) ActiveLabel() string {
	if c == nil {
		return "Follow terminal"
	}
	return c.active.label
}

// Choices returns automatic mode and every discovered file theme.
func (c *ThemeCatalog) Choices() []ThemeChoice {
	if c == nil {
		return []ThemeChoice{{ID: ThemeAuto, Label: "Follow terminal"}}
	}
	return append([]ThemeChoice(nil), c.choices...)
}

func (c *ThemeCatalog) selectTheme(selection string) (resolvedTheme, error) {
	definition, err := c.load(selection)
	if err != nil {
		return resolvedTheme{}, err
	}
	c.selection = canonicalThemeID(selection)
	c.active = definition
	return definition, nil
}

func (c *ThemeCatalog) reload() error {
	if c == nil || c.selection != ThemeAuto {
		return nil
	}
	definition, err := c.load(ThemeAuto)
	if err != nil {
		return err
	}
	c.active = definition
	return nil
}

func (m *Model) reloadTheme() {
	if m.themes == nil {
		return
	}
	_ = m.themes.reload()
}

func (c *ThemeCatalog) load(selection string) (resolvedTheme, error) {
	id := normalizeThemeID(selection)
	switch id {
	case "", ThemeAuto:
		return c.automaticTheme(), nil
	default:
		if strings.ContainsAny(id, `/\`) || strings.HasPrefix(id, ".") {
			return resolvedTheme{}, fmt.Errorf("unknown TUI theme %q", selection)
		}
		path := ""
		for _, v := range slices.Backward(c.themeDirs) {
			candidate := filepath.Join(v, id, "colors.toml")
			if regularFile(candidate) {
				path = candidate
				break
			}
		}
		if path == "" {
			return resolvedTheme{}, fmt.Errorf("unknown TUI theme %q", selection)
		}
		return loadThemeFile(path, id)
	}
}

func (c *ThemeCatalog) discoverChoices() []ThemeChoice {
	choices := []ThemeChoice{{ID: ThemeAuto, Label: "Follow terminal"}}
	names := make(map[string]bool)
	for _, root := range c.themeDirs {
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			if entry.IsDir() && regularFile(filepath.Join(root, entry.Name(), "colors.toml")) {
				names[entry.Name()] = true
			}
		}
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	slices.Sort(ordered)
	for _, name := range ordered {
		choices = append(choices, ThemeChoice{ID: name, Label: themeLabel(name)})
	}
	return choices
}

func (c *ThemeCatalog) automaticTheme() resolvedTheme {
	name := readTrimmed(filepath.Join(c.currentDir, "theme.name"))
	definition := autoTheme()
	if name != "" {
		definition.label += " (Omarchy: " + themeLabel(name) + ")"
	}
	return definition
}

func autoTheme() resolvedTheme {
	return resolvedTheme{
		id: ThemeAuto, label: "Follow terminal", palette: nativePalette(),
	}
}

func loadThemeFile(path, name string) (resolvedTheme, error) {
	values, err := readColorValues(path)
	if err != nil {
		return resolvedTheme{}, err
	}
	required := []string{
		"background", "foreground", "muted", "accent", "selection",
		"red", "yellow", "green", "cyan", "magenta",
	}
	for _, key := range required {
		if !hexColor(values[key]) {
			return resolvedTheme{}, fmt.Errorf("theme %s has invalid %s", name, key)
		}
	}
	selectedText := values["bright_foreground"]
	if !hexColor(selectedText) {
		selectedText = values["foreground"]
	}
	return resolvedTheme{
		id: name, label: themeLabel(name), paintBackground: true,
		palette: palette{
			background:   lipgloss.Color(values["background"]),
			text:         lipgloss.Color(values["foreground"]),
			muted:        lipgloss.Color(values["muted"]),
			separator:    lipgloss.Color(values["muted"]),
			accent:       lipgloss.Color(values["accent"]),
			info:         lipgloss.Color(values["cyan"]),
			success:      lipgloss.Color(values["green"]),
			warning:      lipgloss.Color(values["yellow"]),
			danger:       lipgloss.Color(values["red"]),
			magenta:      lipgloss.Color(values["magenta"]),
			selected:     lipgloss.Color(values["selection"]),
			selectedText: lipgloss.Color(selectedText),
		},
	}, nil
}

func readColorValues(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read TUI theme: %w", err)
	}
	defer file.Close()
	values := make(map[string]string)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.Trim(strings.TrimSpace(parts[1]), "\"")
		values[key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read TUI theme: %w", err)
	}
	return values, nil
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func readTrimmed(path string) string {
	value, _ := os.ReadFile(path)
	return strings.TrimSpace(string(value))
}

func normalizeThemeID(value string) string {
	return strings.Trim(strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), " ", "-")), "-")
}

func canonicalThemeID(value string) string {
	id := normalizeThemeID(value)
	switch id {
	case "", ThemeAuto:
		return ThemeAuto
	default:
		return id
	}
}

func themeLabel(value string) string {
	if value == "" {
		return "Omarchy"
	}
	return titleCase(strings.ReplaceAll(value, "-", " "))
}

func hexColor(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	for _, character := range value[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", character) {
			return false
		}
	}
	return true
}
