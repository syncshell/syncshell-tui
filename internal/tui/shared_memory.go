// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
)

// remembered is what the TUI keeps for the next start. It is only about looks,
// so a file that is missing or broken counts as empty.
type remembered struct {
	Folded   map[string]bool       `json:"folded"`             // groups of the details
	NerdFont *bool                 `json:"nerdFont,omitempty"` // a font with the icons is installed; nil before the first look
	Chosen   map[string]menuChoice `json:"chosen,omitempty"`   // the theme and the icons, from the menu
}

// MemoryPath is where the TUI keeps what it remembers, or "" without a home.
func MemoryPath() string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		if directory, err := os.UserConfigDir(); err == nil {
			return filepath.Join(directory, "syncshell-tui", "state.json")
		}
		return ""
	}
	directory := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(directory) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		directory = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(directory, "syncshell-tui", "state.json")
}

func readMemory(path string) remembered {
	var memory remembered
	if data, err := os.ReadFile(path); err != nil || json.Unmarshal(data, &memory) != nil {
		memory = remembered{}
	}
	if memory.Folded == nil {
		memory.Folded = map[string]bool{}
	}
	return memory
}

func (r remembered) write(path string) error {
	if path == "" {
		return nil
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Another TUI may read it right now, so it is replaced as a whole.
	next, err := os.CreateTemp(filepath.Dir(path), "state-*")
	if err != nil {
		return err
	}
	_, err = next.Write(data)
	if closed := next.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(next.Name(), path)
	}
	if err != nil {
		_ = os.Remove(next.Name())
	}
	return err
}
