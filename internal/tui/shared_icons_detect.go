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
)

// DetectIcons chooses Nerd Font icons where something has them: the terminal,
// or a font on this computer that the terminal can fall back to. No program can
// see whether an icon came out as a box, so in doubt it is Unicode.
func DetectIcons(getenv func(string) string, installed func() bool) IconProfile {
	term := getenv("TERM")
	if term == "linux" || term == "dumb" || getenv("XTERM_VERSION") != "" {
		return IconUnicode // these take their glyphs from one font only
	}
	// Inside tmux these name the terminal that the server was started in.
	if getenv("TMUX") == "" {
		program := strings.ToLower(getenv("TERM_PROGRAM"))
		if program == "ghostty" || program == "wezterm" || term == "xterm-ghostty" {
			return IconNerd
		}
	}
	if getenv("SSH_CONNECTION") == "" && installed() {
		return IconNerd
	}
	return IconUnicode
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
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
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

// nextIcons is the way out when icons show as boxes.
func (m Model) nextIcons() Model {
	order := map[IconProfile]IconProfile{IconNerd: IconUnicode, IconUnicode: IconASCII, IconASCII: IconNerd}
	m.icons = newIconSet(order[m.icons.profile])
	m.iconsAuto = false
	m.feedback = footerNote{text: "Icons: " + iconLabels[m.icons.profile] +
		"; start with -icons " + string(m.icons.profile) + " to keep them", role: roleSuccess}
	return m
}

var iconLabels = map[IconProfile]string{IconNerd: "Nerd Font", IconUnicode: "Unicode", IconASCII: "ASCII"}
