// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/syncshell/syncshell-tui/internal/tui"
)

// A wrong option is refused before anything looks for Syncthing.
func TestRunRejectsUnknownValues(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]string{
		"-icons=emoji":     "invalid icon profile",
		"-theme=missing":   "unknown TUI theme",
		"-color=sometimes": "invalid color mode",
	} {
		err := run(context.Background(), []string{value}, strings.NewReader(""), io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", value, err, want)
		}
	}
}

// What stands in the command wins, also if it is the default.
func TestOptionsWinOverTheFile(t *testing.T) {
	settings := tui.Settings{Theme: "dark", Icons: "ascii", ReadOnly: true}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for text, want := range map[string]options{
		"":                                    {theme: "dark", icons: "ascii", readOnly: true},
		"-theme=auto -intro -read-only=false": {theme: "auto", icons: "ascii", intro: true},
		"-icons=nerd":                         {theme: "dark", icons: "nerd", readOnly: true},
	} {
		got, err := parseOptions(strings.Fields(text), io.Discard)
		if got.settle(settings); err != nil || got.theme != want.theme || got.icons != want.icons || got.intro != want.intro || got.readOnly != want.readOnly {
			t.Errorf("%q: %+v, %v", text, got, err)
		}
	}
}

func TestDefaultConfigIsPrinted(t *testing.T) {
	t.Parallel()
	var output strings.Builder
	if err := run(t.Context(), []string{"-default-config"}, strings.NewReader(""), &output, io.Discard); err != nil || output.String() != tui.DefaultSettings {
		t.Errorf("%q, %v", output.String(), err)
	}
}
