// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build !linux

package localfiles

import (
	"context"
	"errors"

	"github.com/omarchy-QOL/syncshell-tui/internal/conflicts"
)

// Verify reports unavailable local actions on unverified platforms.
func Verify(context.Context, Instance) Capabilities {
	return Capabilities{Reason: "local conflict actions are currently supported on Linux"}
}

// Restore reports unavailable local actions on unverified platforms.
func Restore(string, string, conflicts.Group, conflicts.File) error {
	return errors.New("local conflict restore is unavailable on this platform")
}

// OpenDirectory reports unavailable local actions on unverified platforms.
func OpenDirectory(context.Context, string, string, string) error {
	return errors.New("opening conflict directories is unavailable on this platform")
}
