// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

// Package launch starts a Syncthing that has never run, when the user asks.
// It never enables a start at login.
package launch

import (
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Installed reports whether syncthing is in PATH.
func Installed() bool {
	_, err := exec.LookPath("syncthing")
	return err == nil
}

// Start uses the user's service where there is one, otherwise a detached
// "syncthing serve --no-browser". The words are shared with the GUI.
func Start() error {
	const unit = "syncthing.service"
	if runtime.GOOS == "linux" && exec.Command("systemctl", "--user", "cat", unit).Run() == nil {
		output, err := exec.Command("systemctl", "--user", "start", unit).CombinedOutput()
		if err != nil {
			if first, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n"); first != "" {
				return errors.New(first)
			}
			return err
		}
		return nil
	}
	command := exec.Command("syncthing", "serve", "--no-browser")
	detach(command)
	if err := command.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()
	select {
	case <-ended:
		//lint:ignore ST1005 shown as a sentence, in the words of the GUI
		return errors.New("It stopped right away.")
	case <-time.After(2 * time.Second):
		return nil
	}
}
