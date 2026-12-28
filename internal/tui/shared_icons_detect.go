// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// DetectIcons chooses Nerd Font icons where something has them: the terminal,
// or a font on this computer that the terminal can fall back to. No program can
// see whether an icon came out as a box, so in doubt it is Unicode. A font
// counts if fonts is true; looking for one takes too long to wait for it.
func DetectIcons(getenv func(string) string) (profile IconProfile, fonts bool) {
	term := getenv("TERM")
	if term == "linux" || term == "dumb" || getenv("XTERM_VERSION") != "" {
		return IconUnicode, false // these take their glyphs from one font only
	}
	// Inside tmux these name the terminal that the server was started in.
	if getenv("TMUX") == "" {
		program := strings.ToLower(getenv("TERM_PROGRAM"))
		if program == "ghostty" || program == "wezterm" || term == "xterm-ghostty" {
			return IconNerd, false
		}
	}
	return IconUnicode, getenv("SSH_CONNECTION") == ""
}

// nerdFontMsg says whether a font with the icons is installed.
type nerdFontMsg struct{ found bool }

// fontDelay keeps the search for a font out of the way of the start. Until then
// the answer of the last time counts.
const fontDelay = time.Second

func (m Model) findFontCmd() tea.Cmd {
	if m.memory.NerdFont == nil { // the first time there is no answer yet
		return func() tea.Msg { return nerdFontMsg{m.findFont(m.ctx)} }
	}
	return tea.Tick(fontDelay, func(time.Time) tea.Msg { return nerdFontMsg{m.findFont(m.ctx)} })
}

func (m Model) updateNerdFont(found bool) Model {
	if m.iconsAuto {
		m.icons = newIconSet(map[bool]IconProfile{true: IconNerd, false: IconUnicode}[found])
	}
	if known := m.memory.NerdFont; known == nil || *known != found {
		m.memory.NerdFont = &found
		_ = m.memory.write(m.memoryPath) // the next start only looks again
	}
	return m
}

// NerdFontInstalled looks for a font with two of the icons; the second one
// exists only since Nerd Fonts 3.
func NerdFontInstalled(ctx context.Context) bool {
	switch runtime.GOOS {
	case "windows":
		return false // Windows Terminal does not look into other installed fonts
	case "darwin":
		fonts, _ := filepath.Glob("/Library/Fonts/*Nerd*")
		if home, err := os.UserHomeDir(); err == nil {
			own, _ := filepath.Glob(filepath.Join(home, "Library/Fonts/*Nerd*"))
			fonts = append(fonts, own...)
		}
		return len(fonts) > 0
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second) // without a cache it reads every font
	defer cancel()
	found, err := exec.CommandContext(ctx, "fc-list", ":charset=f024b:charset=f1218", "family").Output()
	return err == nil && len(strings.TrimSpace(string(found))) > 0
}

// bringsNerdFont tells from a terminal's own answer, which also comes through
// SSH, whether it has the icons built in. kitty does since 0.36.
func bringsNerdFont(terminal string) bool {
	terminal = strings.ToLower(terminal)
	if strings.HasPrefix(terminal, "ghostty") || strings.HasPrefix(terminal, "wezterm") {
		return true
	}
	var major, minor int
	if _, err := fmt.Sscanf(terminal, "kitty(%d.%d", &major, &minor); err != nil {
		return false
	}
	return major > 0 || minor >= 36
}

// nextIcons is the way out when icons show as boxes. Automatic comes after Nerd
// Font: it often looks the same as one of the others.
func (m Model) nextIcons() (Model, tea.Cmd) {
	order := map[IconProfile]IconProfile{IconNerd: IconUnicode, IconUnicode: IconASCII, IconASCII: IconNerd}
	if m.icons.profile == IconNerd && !m.iconsFound {
		return m.automaticIcons()
	}
	m.icons = newIconSet(order[m.icons.profile])
	m.iconsAuto, m.iconsFound = false, false
	m.feedback = footerNote{text: "Icons: " + m.iconsLabel(), role: roleSuccess}
	m.choose("icons", string(m.icons.profile), m.settings.Icons)
	return m, nil
}

func (m Model) automaticIcons() (Model, tea.Cmd) {
	profile, fonts := DetectIcons(os.Getenv)
	if fonts {
		if m.findFont == nil {
			m.findFont = NerdFontInstalled
		}
		if known := m.memory.NerdFont; known != nil && *known {
			profile = IconNerd
		}
	}
	m.icons = newIconSet(profile)
	m.iconsAuto, m.iconsFound = true, true
	m.feedback = footerNote{text: "Icons: " + m.iconsLabel(), role: roleSuccess}
	m.choose("icons", "auto", m.settings.Icons)
	return m, m.lookForIcons(fonts)
}

// lookForIcons asks the terminal, and looks for a font if one would help.
func (m Model) lookForIcons(fonts bool) tea.Cmd {
	if !fonts {
		return tea.RequestTerminalVersion
	}
	return tea.Batch(tea.RequestTerminalVersion, m.findFontCmd())
}

func (m Model) iconsLabel() string {
	label := iconLabels[m.icons.profile]
	if m.iconsFound {
		label += " (automatic)"
	}
	return label
}

var iconLabels = map[IconProfile]string{IconNerd: "Nerd Font", IconUnicode: "Unicode", IconASCII: "ASCII"}
