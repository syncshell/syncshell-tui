// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build !unix

package main

import "os"

// notifyThemeReload does nothing where SIGUSR2 does not exist; the theme is
// then read only at startup and from the theme menu.
func notifyThemeReload(chan<- os.Signal) {}
