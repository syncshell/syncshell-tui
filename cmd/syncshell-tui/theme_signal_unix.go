// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// notifyThemeReload relays SIGUSR2, the redraw hint Omarchy sends to terminal apps.
func notifyThemeReload(signals chan<- os.Signal) {
	signal.Notify(signals, syscall.SIGUSR2)
}
