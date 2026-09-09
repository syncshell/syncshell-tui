// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

// Package localfiles provides explicitly verified host-side conflict actions.
package localfiles

import (
	"context"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

// Instance is the narrow daemon identity needed for host verification.
type Instance interface {
	Endpoint() string
	ConfigPath() string
	Local() bool
	SystemPaths(context.Context) (syncthing.SystemPaths, error)
}

// Capabilities separates filesystem authority from graphical launching.
type Capabilities struct {
	Restore bool
	Open    bool
	Reason  string
}
