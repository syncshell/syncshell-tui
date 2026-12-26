// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"bufio"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/colorprofile"
)

// The themes that follow the terminal. Dark and light tell the TUI what the
// background is, for a terminal that does not say it or says it wrong.
const (
	ThemeAuto  = "auto"
	ThemeDark  = "dark"
	ThemeLight = "light"
)

// The backgrounds assumed for them. They are the hardest cases, a light dark
// one and a dark light one, so the colors can be read on all others as well.
var assumedBackgrounds = map[string]color.Color{
	ThemeDark: rgb("#333a48"), ThemeLight: rgb("#e4e6ea"),
}

func terminalThemes() []ThemeChoice {
	return []ThemeChoice{
		{ThemeAuto, "Follow terminal"}, {ThemeDark, "Dark background"}, {ThemeLight, "Light background"},
	}
}

// ThemeChoice is one selectable TUI palette.
type ThemeChoice struct {
	ID    string
	Label string
}

type resolvedTheme struct {
	id    string
	label string
	file  *themeSource // nil for the themes that follow the terminal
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
	if c.selection == ThemeAuto {
		return c.automaticTheme().label // the desktop theme may have changed
	}
	return c.active.label
}

// Choices returns automatic mode and every discovered file theme.
func (c *ThemeCatalog) Choices() []ThemeChoice {
	if c == nil {
		return terminalThemes()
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
	return nil
}

// source is where the colors come from: the file of a named theme, otherwise
// the terminal. A file needs exact colors; with only the terminal's own 16 it
// cannot be shown, and the TUI follows the terminal instead.
func (c *ThemeCatalog) source(terminal themeSource, profile colorprofile.Profile) themeSource {
	if c == nil {
		return terminal
	}
	if c.active.file != nil && profile > colorprofile.ANSI {
		return *c.active.file
	}
	assumed := assumedBackgrounds[c.selection]
	if assumed != nil && (terminal.background == nil ||
		opposite(terminal.background) != opposite(assumed)) {
		terminal.background, terminal.text = assumed, nil
	}
	return terminal
}

func (c *ThemeCatalog) load(selection string) (resolvedTheme, error) {
	id := normalizeThemeID(selection)
	switch id {
	case "", ThemeAuto:
		return c.automaticTheme(), nil
	case ThemeDark:
		return resolvedTheme{id: id, label: "Dark background"}, nil
	case ThemeLight:
		return resolvedTheme{id: id, label: "Light background"}, nil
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
	choices := terminalThemes()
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
	definition := resolvedTheme{id: ThemeAuto, label: "Follow terminal"}
	if name != "" {
		definition.label += " (Omarchy: " + themeLabel(name) + ")"
	}
	return definition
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
	source := &themeSource{
		background: rgb(values["background"]), text: rgb(values["foreground"]),
		accent: rgb(values["accent"]), selection: rgb(values["selection"]), paint: true,
	}
	for slot, key := range map[int]string{
		slotRed: "red", slotGreen: "green", slotYellow: "yellow", slotMagenta: "magenta",
		slotCyan: "cyan", slotGray: "muted",
	} {
		source.ansi[slot] = rgb(values[key])
	}
	return resolvedTheme{id: name, label: themeLabel(name), file: source}, nil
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
