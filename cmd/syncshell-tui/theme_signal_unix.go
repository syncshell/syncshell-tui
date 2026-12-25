// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// surviveThemeSignal takes SIGUSR2, the redraw hint Omarchy sends to terminal
// apps, which would otherwise end the program.
func surviveThemeSignal() { signal.Notify(make(chan os.Signal, 1), syscall.SIGUSR2) }
