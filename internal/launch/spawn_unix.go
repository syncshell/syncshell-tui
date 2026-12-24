// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build unix

package launch

import (
	"os/exec"
	"syscall"
)

// spawn starts a command in its own session, so closing the terminal does not
// stop it. Waiting on it only reaps it; it does not tie it to the TUI.
func spawn(name string, args ...string) (<-chan error, error) {
	command := exec.Command(name, args...)
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return nil, err
	}
	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()
	return exited, nil
}
