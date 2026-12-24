// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build unix

package launch

import (
	"os/exec"
	"syscall"
)

// detach lets Syncthing outlive the TUI and the terminal.
func detach(command *exec.Cmd) { command.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
