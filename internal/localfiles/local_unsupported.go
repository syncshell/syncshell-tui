// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

//go:build !linux

package localfiles

import (
	"context"
	"errors"

	"github.com/syncshell/syncshell-tui/internal/conflicts"
)

// Verify reports unavailable local actions on unverified platforms.
func Verify(context.Context, Instance) Capabilities {
	return Capabilities{Reason: "local conflict actions are currently supported on Linux"}
}

// TrashDirectory reports unavailable local actions on unverified platforms.
func TrashDirectory() (string, error) {
	return "", errors.New("local conflict actions are unavailable on this platform")
}

// Keep reports unavailable local actions on unverified platforms.
func Keep(string, string, string, conflicts.Group, string) error {
	return errors.New("local conflict actions are unavailable on this platform")
}

// Restore reports unavailable local actions on unverified platforms.
func Restore(string, string, conflicts.Group, conflicts.File) error {
	return errors.New("local conflict restore is unavailable on this platform")
}
