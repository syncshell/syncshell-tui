// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

// Package launch starts a Syncthing that has never run, when the user asks.
// It only starts it: it never enables a start at login.
package launch

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
)

// Starter runs commands through replaceable functions, so tests never reach
// the real user manager: systemctl --user talks to it whatever HOME says.
type Starter struct {
	LookPath func(string) (string, error)
	// Run waits for a command and returns its combined output.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
	// Spawn starts a command detached, so it outlives the TUI.
	Spawn func(name string, args ...string) error
}

// Default runs real commands.
func Default() Starter {
	return Starter{LookPath: exec.LookPath, Run: run, Spawn: spawn}
}

// Installed reports whether syncthing is in PATH.
func (s Starter) Installed() bool {
	_, err := s.LookPath("syncthing")
	return err == nil
}

// Start starts Syncthing through its user unit on Linux, otherwise as a
// detached "syncthing serve --no-browser".
func (s Starter) Start(ctx context.Context) error {
	if s.hasUserUnit(ctx) {
		output, err := s.Run(ctx, "systemctl", "--user", "start", "syncthing.service")
		if err != nil {
			return reason(output, err)
		}
		return nil
	}
	path, err := s.LookPath("syncthing")
	if err != nil {
		return errors.New("syncthing is not installed")
	}
	return s.Spawn(path, "serve", "--no-browser")
}

func (s Starter) hasUserUnit(ctx context.Context) bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if _, err := s.LookPath("systemctl"); err != nil {
		return false
	}
	_, err := s.Run(ctx, "systemctl", "--user", "cat", "syncthing.service")
	return err == nil
}

// reason is the command's last output line, the part a person can act on.
func reason(output []byte, err error) error {
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return errors.New(last)
	}
	return err
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}
