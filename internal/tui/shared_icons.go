// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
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

// The Unicode column has only symbols that sit in their cell in Noto Sans Mono,
// DejaVu Sans Mono, Ubuntu Mono, Hack, Liberation Mono and Adwaita Mono. Noto
// draws many others half a cell too far right, such as U+25B6, U+25C6 and U+2297;
// U+2225 is a box in some. Nerd icons are all of one size.
var iconRegistry = map[string]iconGlyphs{
	"archive":           {"≡", "󰀼", "A"},
	"arrow-down-up":     {"↕", "󰹹", "U"},
	"arrow-left-right":  {"⇄", "󰹳", "S"},
	"check":             {"✓", "󰄬", "+"},
	"circle-alert":      {"×", "󰀨", "!"},
	"clock":             {"◷", "󰥔", "T"},
	"cloud-download":    {"↓", "󰅢", "v"},
	"compare":           {"⇄", "󰹳", "="},
	"copy":              {"+", "󰆏", "c"},
	"disclosure-closed": {"►", "▶", ">"},
	"disclosure-open":   {"▼", "▼", "v"},
	"dot":               {"●", "󰝥", "*"},
	"download":          {"↓", "󰇚", "v"},
	"fold-closed":       {"›", "󰅂", "+"},
	"fold-open":         {"∨", "󰅀", "-"},
	"here-another":      {"◕", "󱎖", "%"},
	"here-latest":       {"●", "󰝥", "*"},
	"here-nothing":      {"○", "󰝦", "o"},
	"open":              {"↗", "󰏌", ">"},
	"rename":            {"»", "󰏫", ">"}, // a pen does not fit into its cell in some fonts
	"remote-source":     {"□", "󰍹", "R"},
	"file":              {"□", "󰈔", "."},
	"folder":            {"■", "󰉋", "/"},
	"folder-open":       {"■", "󰝰", "/"},
	"globe":             {"◎", "󰖟", "@"},
	"handshake":         {"⇄", "󱈘", "H"},
	"house":             {"⌂", "󰋜", "~"},
	"qr":                {"⊞", "󰐲", "#"},
	"local-state":       {"⌂", "󰋜", "~"}, // an amount, so not in the green of a state
	"info":              {"i", "󰋼", "i"},
	"internet":          {"◎", "󰖟", "@"},
	"lan":               {"◉", "󰛳", "N"},
	"monitor":           {"□", "󰍹", "M"},
	"network":           {"◉", "󰛳", "N"},
	"pause":             {"‖", "󰏤", "="},
	"relay":             {"⇄", "󰒍", "P"},
	"remote":            {"○", "󰍹", "R"},
	"selected":          {"►", "▶", ">"},
	"shield-user":       {"◉", "󰒘", "U"},
	"shuffle":           {"⇅", "󰒟", "s"},
	"signal":            {"▂▄▆", "󰤨", "|"},
	"status-small":      {"●", "●", "o"},
	"tag":               {"#", "󰓹", "#"},
	"this-device":       {"☗", "\uf015", "~"}, // a house as tall as the @ before it
	"triangle-alert":    {"▲", "󰀦", "!"},
	"upload":            {"↑", "󰕒", "^"},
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
		return "", fmt.Errorf("invalid icon profile %q: use auto, nerd, unicode, or ascii", value)
	}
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
		return m.styles.warning.Render(glyph)
	case "house", "lan", "check", "download", "dot":
		return m.styles.success.Render(glyph)
	case "internet", "globe", "local-state", "network", "info", "monitor", "signal":
		return m.styles.info.Render(glyph)
	case "relay", "upload", "shuffle":
		return m.styles.magenta.Render(glyph)
	case "triangle-alert":
		return m.styles.warning.Render(glyph)
	case "circle-alert":
		return m.styles.danger.Render(glyph)
	case "remote":
		return m.styles.muted.Render(glyph)
	default:
		return m.styles.accent.Render(glyph)
	}
}
