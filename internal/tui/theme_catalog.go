// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	ThemeAuto     = "auto"
	ThemeTerminal = "terminal"
)

// ThemeReloadMsg requests a reload of the active system-following palette.
type ThemeReloadMsg struct{}

// ThemeChoice is one selectable TUI palette.
type ThemeChoice struct {
	ID    string
	Label string
}

type themeDefinition struct {
	id      string
	label   string
	palette palette
}

// ThemeCatalog resolves terminal-native and Omarchy palettes.
type ThemeCatalog struct {
	selection  string
	active     themeDefinition
	currentDir string
	stockDir   string
	userDir    string
	omarchy    bool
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
	stockRoot := os.Getenv("OMARCHY_PATH")
	if stockRoot == "" {
		stockRoot = "/usr/share/omarchy"
	}
	catalog := &ThemeCatalog{
		currentDir: filepath.Join(stateHome, "omarchy", "current"),
		stockDir:   filepath.Join(stockRoot, "themes"),
		userDir:    filepath.Join(configHome, "omarchy", "themes"),
	}
	catalog.omarchy = isOmarchyOS("/etc/os-release") ||
		regularFile(filepath.Join(catalog.currentDir, "theme", "colors.toml"))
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
		return ThemeTerminal
	}
	return c.selection
}

// ActiveLabel returns the palette currently applied to the TUI.
func (c *ThemeCatalog) ActiveLabel() string {
	if c == nil {
		return "Terminal palette"
	}
	return c.active.label
}

// Choices returns every terminal and discovered Omarchy choice.
func (c *ThemeCatalog) Choices() []ThemeChoice {
	if c == nil {
		return []ThemeChoice{{ID: ThemeTerminal, Label: "Terminal palette"}}
	}
	return append([]ThemeChoice(nil), c.choices...)
}

func (c *ThemeCatalog) selectTheme(selection string) error {
	definition, err := c.load(selection)
	if err != nil {
		return err
	}
	c.selection = canonicalThemeID(selection)
	c.active = definition
	applyPalette(definition.palette)
	return nil
}

func (c *ThemeCatalog) reload() (bool, error) {
	if c == nil || c.selection != ThemeAuto {
		return false, nil
	}
	definition, err := c.load(ThemeAuto)
	if err != nil {
		return false, err
	}
	changed := definition.label != c.active.label
	c.active = definition
	if changed {
		applyPalette(definition.palette)
	}
	return changed, nil
}

func (m *Model) reloadTheme() {
	if m.themes == nil {
		return
	}
	changed, err := m.themes.reload()
	if err != nil {
		return
	}
	if changed {
		m.loadingSpinner.Style = defaultStyles.accent
	}
}

func (c *ThemeCatalog) load(selection string) (themeDefinition, error) {
	id := normalizeThemeID(selection)
	switch id {
	case "", ThemeAuto, "system", "omarchy":
		return c.systemTheme(), nil
	case ThemeTerminal:
		return terminalTheme(), nil
	default:
		if strings.ContainsAny(id, `/\`) || strings.HasPrefix(id, ".") {
			return themeDefinition{}, fmt.Errorf("unknown TUI theme %q", selection)
		}
		path := filepath.Join(c.userDir, id, "colors.toml")
		if !regularFile(path) {
			path = filepath.Join(c.stockDir, id, "colors.toml")
		}
		if !regularFile(path) {
			return themeDefinition{}, fmt.Errorf("unknown TUI theme %q", selection)
		}
		return loadThemeFile(path, id)
	}
}

func (c *ThemeCatalog) discoverChoices() []ThemeChoice {
	choices := []ThemeChoice{
		{ID: ThemeAuto, Label: "Follow terminal / Omarchy"},
		{ID: ThemeTerminal, Label: "Terminal palette"},
	}
	names := make(map[string]bool)
	for _, root := range []string{c.stockDir, c.userDir} {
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
	sort.Strings(ordered)
	for _, name := range ordered {
		choices = append(choices, ThemeChoice{ID: name, Label: themeLabel(name)})
	}
	return choices
}

func (c *ThemeCatalog) systemTheme() themeDefinition {
	definition := terminalTheme()
	definition.id = ThemeAuto
	definition.label = "Follow terminal"
	if c.omarchy {
		name := readTrimmed(filepath.Join(c.currentDir, "theme.name"))
		if name != "" {
			definition.label += " (Omarchy: " + themeLabel(name) + ")"
		}
	}
	return definition
}

func terminalTheme() themeDefinition {
	return themeDefinition{
		id: ThemeTerminal, label: "Terminal palette", palette: nativePalette,
	}
}

func loadThemeFile(path, name string) (themeDefinition, error) {
	values, err := readColorValues(path)
	if err != nil {
		return themeDefinition{}, err
	}
	required := []string{
		"background", "foreground", "muted", "accent", "selection",
		"red", "yellow", "green", "cyan", "magenta",
	}
	for _, key := range required {
		if !hexColor(values[key]) {
			return themeDefinition{}, fmt.Errorf("theme %s has invalid %s", name, key)
		}
	}
	selectedText := values["bright_foreground"]
	if !hexColor(selectedText) {
		selectedText = values["foreground"]
	}
	return themeDefinition{
		id: name, label: themeLabel(name),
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

func isOmarchyOS(path string) bool {
	values, err := readColorValues(path)
	return err == nil && strings.EqualFold(values["ID"], "omarchy")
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
	case "", ThemeAuto, "system", "omarchy":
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
