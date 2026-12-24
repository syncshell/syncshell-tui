// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build !unix

package launch

import "os/exec"

func spawn(name string, args ...string) (<-chan error, error) {
	command := exec.Command(name, args...)
	if err := command.Start(); err != nil {
		return nil, err
	}
	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()
	return exited, nil
}
