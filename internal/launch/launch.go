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
	"time"
)

// ErrStoppedAtOnce is the reason when Syncthing ends right after its start;
// the words are shared with the tray app and the GUI.
var ErrStoppedAtOnce = errors.New("It stopped right away.")

// settle is how long a fresh Syncthing must keep running to count as started.
const settle = time.Second

// Starter runs commands through replaceable functions, so tests never reach
// the real user manager: systemctl --user talks to it whatever HOME says.
type Starter struct {
	LookPath func(string) (string, error)
	// Run waits for a command and returns its combined output.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
	// Spawn starts a command detached, so it outlives the TUI; exited
	// receives once the command ends.
	Spawn func(name string, args ...string) (exited <-chan error, err error)
	// Settle is how long the started Syncthing must keep running.
	Settle time.Duration
}

// Default runs real commands.
func Default() Starter {
	return Starter{LookPath: exec.LookPath, Run: run, Spawn: spawn, Settle: settle}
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
		if err := s.wait(ctx, nil); err != nil {
			return err
		}
		// A unit can start and fail at once; is-active then says so.
		if _, err := s.Run(ctx, "systemctl", "--user", "is-active", "syncthing.service"); err != nil {
			return ErrStoppedAtOnce
		}
		return nil
	}
	path, err := s.LookPath("syncthing")
	if err != nil {
		return errors.New("syncthing is not installed")
	}
	exited, err := s.Spawn(path, "serve", "--no-browser")
	if err != nil {
		return err
	}
	return s.wait(ctx, exited)
}

// wait gives the new Syncthing Settle to fail; exited may be nil.
func (s Starter) wait(ctx context.Context, exited <-chan error) error {
	timer := time.NewTimer(s.Settle)
	defer timer.Stop()
	select {
	case <-exited:
		return ErrStoppedAtOnce
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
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

// reason is the first line systemctl gives, shown under the failure.
func reason(output []byte, err error) error {
	first, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
	if first = strings.TrimSpace(first); first != "" {
		return errors.New(first)
	}
	return err
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}
