// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	_ "embed" // the file that explains each setting
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// DefaultSettings is the file with every setting at its default.
//
//go:embed tui.toml
var DefaultSettings string

// Settings is what somebody wrote into tui.toml.
type Settings struct {
	Intro    bool     `toml:"intro"`
	Theme    string   `toml:"theme"`
	Icons    string   `toml:"icons"`
	Tabs     []string `toml:"tabs"`
	Views    []string `toml:"views"`
	Split    int      `toml:"split"`
	Mouse    bool     `toml:"mouse"`
	ReadOnly bool     `toml:"read_only"`
}

var (
	tabNames  = []string{"overview", "notifications", "conflicts"} // as overviewTab and so on
	viewNames = []string{"files", "folders", "devices"}            // as filesFocus and so on
)

const leastSplit, mostSplit = 20, 80

func defaultSettings() Settings {
	return Settings{Intro: true, Theme: ThemeAuto, Icons: "auto", Tabs: tabNames, Views: viewNames, Split: 50, Mouse: true}
}

// SettingsPath is where tui.toml belongs, beside the themes.
func SettingsPath() string {
	directory := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(directory) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		directory = filepath.Join(home, ".config")
	}
	return filepath.Join(directory, "syncshell", "tui.toml")
}

// wantsReadOnly finds the wish in a file that cannot be read as a whole.
var wantsReadOnly = regexp.MustCompile(`(?m)^\s*read_only\s*=\s*["']?(true|on|yes|1)`)

// ReadSettings returns the settings of a file, and what is wrong with it. Each
// wrong one keeps its default, so a typo never keeps the TUI from starting.
func ReadSettings(path string) (settings Settings, problems []string) {
	settings = defaultSettings()
	text, err := os.ReadFile(path)
	if path == "" || errors.Is(err, fs.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		settings.ReadOnly = true // nobody knows what it says
		return settings, []string{"cannot be read, so nothing can be changed: " + err.Error()}
	}
	var values map[string]toml.Primitive
	about, err := toml.Decode(string(text), &values)
	if err != nil {
		settings.ReadOnly = wantsReadOnly.Match(text)
		var parse toml.ParseError
		if errors.As(err, &parse) {
			return settings, []string{fmt.Sprintf("line %d: %s", parse.Position.Line, parse.Message)}
		}
		return settings, []string{err.Error()}
	}
	wrong := func(name, want string) { problems = append(problems, name+" is not "+want) }
	take := func(name, want string, target any) bool {
		value, there := values[name]
		delete(values, name)
		if there && about.PrimitiveDecode(value, target) != nil {
			wrong(name, want)
			return false
		}
		return there
	}
	usual := settings
	if !take("intro", "true or false", &settings.Intro) {
		settings.Intro = usual.Intro
	}
	if !take("mouse", "true or false", &settings.Mouse) {
		settings.Mouse = usual.Mouse
	}
	if _, there := values["read_only"]; !take("read_only", "true or false", &settings.ReadOnly) {
		settings.ReadOnly = there // rather too careful
	}
	if !take("theme", "a name", &settings.Theme) {
		settings.Theme = usual.Theme
	}
	if !take("icons", "a name", &settings.Icons) {
		settings.Icons = usual.Icons
	} else if _, err := ParseIconProfile(settings.Icons); err != nil && settings.Icons != "auto" {
		wrong("icons", "auto, nerd, unicode or ascii")
		settings.Icons = usual.Icons
	}
	if !take("split", "a number", &settings.Split) {
		settings.Split = usual.Split
	} else if settings.Split < leastSplit || settings.Split > mostSplit {
		wrong("split", fmt.Sprintf("between %d and %d", leastSplit, mostSplit))
		settings.Split = usual.Split
	}
	for name, order := range map[string]struct {
		target *[]string
		all    []string
	}{"tabs": {&settings.Tabs, tabNames}, "views": {&settings.Views, viewNames}} {
		var wanted []string
		if take(name, "a list of names", &wanted) {
			if slices.ContainsFunc(wanted, func(one string) bool { return !slices.Contains(order.all, one) }) {
				wrong(name, "a list of "+strings.Join(order.all, ", "))
			}
			*order.target = complete(wanted, order.all)
		}
	}
	for _, name := range sortedKeys(values) {
		problems = append(problems, name+" is unknown")
	}
	slices.Sort(problems)
	return settings, problems
}

// complete keeps the wanted order, and what it leaves out comes behind: nothing
// can get lost that way.
func complete(wanted, all []string) []string {
	var order []string
	for _, name := range slices.Concat(wanted, all) {
		if slices.Contains(all, name) && !slices.Contains(order, name) {
			order = append(order, name)
		}
	}
	return order
}

// places turns names into their numbers.
func places(order, all []string) []int {
	numbers := make([]int, 0, len(all))
	for _, name := range complete(order, all) {
		numbers = append(numbers, slices.Index(all, name))
	}
	return numbers
}

func (m *Model) applySettings(options Options) {
	m.settings = options.Settings
	m.split, m.noMouse, m.readOnly = cmp.Or(m.settings.Split, 50), m.settings.Split != 0 && !m.settings.Mouse, m.settings.ReadOnly
	m.tabOrder, m.viewOrder = places(m.settings.Tabs, tabNames), places(m.settings.Views, viewNames)
	m.activeTab, m.focus = m.tabOrder[0], m.viewOrder[0]
	if len(options.Problems) > 0 {
		m.feedback = footerNote{text: "tui.toml: " + strings.Join(options.Problems, "; "), role: roleWarning}
	}
}

// menuChoice is what somebody picked in the menu, with what the file said then. The
// later one of the two counts: once the file says something else, it wins.
type menuChoice struct {
	Value string `json:"value"`
	File  string `json:"file"`
}

func (r remembered) choice(name, file string) string {
	if one, there := r.Chosen[name]; there && one.File == file {
		return one.Value
	}
	return file
}

// Choice is what a setting is now, after the file and the menu.
func Choice(name, file string) string { return readMemory(MemoryPath()).choice(name, file) }

func (m *Model) choose(name, value, file string) {
	if m.memory.Chosen == nil {
		m.memory.Chosen = map[string]menuChoice{}
	}
	m.memory.Chosen[name] = menuChoice{value, file}
	if err := m.memory.write(m.memoryPath); err != nil {
		m.feedback = footerNote{text: "Chosen only until you quit: " + err.Error(), role: roleWarning}
	}
}

func (m Model) tabTitles() string {
	titles := make([]string, len(m.tabOrder))
	for index, tab := range m.tabOrder {
		titles[index] = titleCase(tabNames[tab])
	}
	return strings.Join(titles, ", ")
}
