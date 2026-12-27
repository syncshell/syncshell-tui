// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

//go:build unix

package launch

import (
	"os/exec"
	"syscall"
)

// detach lets Syncthing outlive the TUI and the terminal.
func detach(command *exec.Cmd) { command.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
