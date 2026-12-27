// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

//go:build linux

package localfiles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// realItem refuses a path that leads through a link: it could end anywhere.
func realItem(root, within string) (string, os.FileInfo, error) {
	fd, err := openDirectory(root, filepath.Dir(within))
	if errors.Is(err, unix.ENOENT) {
		return "", nil, errors.New("this is not on this computer")
	} else if err != nil {
		return "", nil, fmt.Errorf("this path cannot be opened: %w", err)
	}
	unix.Close(fd)
	return statItem(root, within)
}

func launch(ctx context.Context, path string) error {
	if err := exec.CommandContext(ctx, "xdg-open", path).Run(); err != nil {
		return fmt.Errorf("could not open it: %w", err)
	}
	return nil
}

// openFile prefers gio: xdg-open gives a file that no program is set for to the
// browser, which downloads it.
func openFile(ctx context.Context, path string) error {
	gio, err := exec.LookPath("gio")
	if err != nil {
		return launch(ctx, path)
	}
	if exec.CommandContext(ctx, gio, "open", path).Run() == nil {
		return nil
	}
	if err := launch(ctx, filepath.Dir(path)); err != nil {
		return err
	}
	return ErrNoProgram
}
