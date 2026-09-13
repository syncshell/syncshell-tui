// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"sort"
)

// IconProfile selects the terminal glyph family.
type IconProfile string

const (
	IconUnicode IconProfile = "unicode"
	IconNerd    IconProfile = "nerd"
	IconASCII   IconProfile = "ascii"
)

type iconGlyphs struct {
	unicode string
	nerd    string
	ascii   string
}

var iconRegistry = map[string]iconGlyphs{
	"archive":           {"▤", "󰀼", "A"},
	"arrow-down-up":     {"↕", "󰹹", "U"},
	"arrow-left-right":  {"↔", "󰹳", "S"},
	"arrow-up-to-line":  {"⇡", "󰘿", "^"},
	"asterisk":          {"*", "󱨕", "*"},
	"book":              {"▥", "󰂺", "B"},
	"calendar":          {"▦", "󰃭", "C"},
	"chart":             {"▥", "󰄧", "G"},
	"check":             {"✓", "󰄬", "+"},
	"circle-alert":      {"!", "󰀦", "!"},
	"circle-arrow-down": {"⇣", "󰁅", "v"},
	"clock":             {"◷", "󰥔", "T"},
	"cloud":             {"☁", "󰅟", "C"},
	"cloud-download":    {"⇣", "󰅧", "v"},
	"copy":              {"⧉", "󰆏", "c"},
	"disclosure-closed": {"▶", "▶", ">"},
	"disclosure-open":   {"▼", "▼", "v"},
	"dot":               {"●", "󰝥", "*"},
	"download":          {"↓", "󰇚", "v"},
	"drive":             {"▰", "󰋊", "D"},
	"eye":               {"◉", "󰈈", "e"},
	"eye-off":           {"◌", "󰈉", "-"},
	"file":              {"·", "󰈔", "f"},
	"files":             {"≡", "󰈙", "F"},
	"filter":            {"≡", "󰈲", "/"},
	"folder":            {"▣", "󰉋", "D"},
	"folder-input":      {"⇥", "󰉒", ">"},
	"folder-open":       {"▾", "󰝰", "v"},
	"globe":             {"◎", "󰖟", "W"},
	"handshake":         {"◇", "󰓆", "H"},
	"heart":             {"♥", "󰋑", "h"},
	"help":              {"?", "󰋗", "?"},
	"hourglass":         {"◫", "󰔛", "w"},
	"house":             {"⌂", "󰋜", "L"},
	"info":              {"i", "󰋼", "i"},
	"internet":          {"◎", "󰖟", "W"},
	"lan":               {"⌁", "󰛳", "N"},
	"link":              {"∽", "󰌷", "l"},
	"lock":              {"◆", "󰌾", "L"},
	"mail":              {"✉", "󰇮", "m"},
	"maximize":          {"□", "󰁌", "+"},
	"message":           {"□", "󰍡", "m"},
	"minimize":          {"▣", "󰘕", "-"},
	"monitor":           {"▣", "󰍹", "M"},
	"network":           {"⌁", "󰛳", "N"},
	"pause":             {"Ⅱ", "󰏤", "P"},
	"pencil":            {"✎", "󰏫", "e"},
	"play":              {"▶", "󰐊", ">"},
	"plus":              {"+", "󰐕", "+"},
	"power":             {"○", "󰐥", "o"},
	"qrcode":            {"▦", "󰐲", "#"},
	"recycle":           {"↻", "󰑌", "r"},
	"refresh":           {"↻", "󰑐", "r"},
	"relay":             {"◇", "󰒍", "P"},
	"remote":            {"◆", "󰍹", "R"},
	"search":            {"⌕", "󰍉", "/"},
	"selected":          {"▸", "󰜴", ">"},
	"settings":          {"*", "󰒓", "s"},
	"share":             {"◇", "󰒗", "S"},
	"shield-user":       {"◆", "󰒘", "U"},
	"shuffle":           {"⇄", "󰒟", "s"},
	"signal":            {"▂▄▆", "󰤨", "|"},
	"signpost":          {"†", "󰗚", "p"},
	"square-minus":      {"−", "󰍶", "-"},
	"stop":              {"■", "󰓛", "x"},
	"status-small":      {"●", "●", "o"},
	"tag":               {"◆", "󰓹", "t"},
	"thumbs-up":         {"+", "󰔓", "+"},
	"trash":             {"×", "󰩺", "x"},
	"triangle-alert":    {"!", "󰀪", "!"},
	"undo":              {"↶", "󰕌", "u"},
	"unlink":            {"∕", "󰌸", "-"},
	"unlock":            {"◇", "󰌿", "U"},
	"upload":            {"↑", "󰕒", "^"},
	"wrench":            {"†", "󰖷", "w"},
	"x":                 {"×", "󰅖", "x"},
	"zap":               {"ϟ", "󰚌", "!"},
}

// ParseIconProfile validates a user-facing icon profile.
func ParseIconProfile(value string) (IconProfile, error) {
	profile := IconProfile(value)
	if profile == "" {
		profile = IconUnicode
	}
	switch profile {
	case IconUnicode, IconNerd, IconASCII:
		return profile, nil
	default:
		return "", fmt.Errorf("invalid icon profile %q: use unicode, nerd, or ascii", value)
	}
}

func iconNames() []string {
	names := make([]string, 0, len(iconRegistry))
	for name := range iconRegistry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type iconSet struct {
	profile IconProfile
}

func newIconSet(profile IconProfile) iconSet {
	if profile == "" {
		profile = IconUnicode
	}
	return iconSet{profile: profile}
}

func (s iconSet) glyph(name string) string {
	icons, ok := iconRegistry[name]
	if !ok {
		return "?"
	}
	switch s.profile {
	case IconNerd:
		return icons.nerd
	case IconASCII:
		return icons.ascii
	default:
		return icons.unicode
	}
}

func (m Model) icon(name string) string {
	glyph := m.icons.glyph(name)
	switch name {
	case "folder", "folder-open", "archive", "clock":
		return defaultStyles.warning.Render(glyph)
	case "house", "lan", "check", "play", "download", "dot":
		return defaultStyles.success.Render(glyph)
	case "internet", "globe", "network", "info", "link", "monitor", "signal":
		return defaultStyles.info.Render(glyph)
	case "relay", "upload", "shuffle":
		return defaultStyles.magenta.Render(glyph)
	case "triangle-alert":
		return defaultStyles.warning.Render(glyph)
	case "circle-alert":
		return defaultStyles.danger.Render(glyph)
	case "remote":
		return defaultStyles.muted.Render(glyph)
	default:
		return defaultStyles.accent.Render(glyph)
	}
}
