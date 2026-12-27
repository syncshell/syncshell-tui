// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

// Package localfiles provides explicitly verified host-side conflict actions.
package localfiles

import (
	"context"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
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
