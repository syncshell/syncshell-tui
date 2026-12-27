// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

//go:build !linux

package localfiles

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

func realItem(root, within string) (string, os.FileInfo, error) { return statItem(root, within) }

func launch(ctx context.Context, path string) error {
	command := exec.CommandContext(ctx, "xdg-open", path)
	switch runtime.GOOS {
	case "darwin":
		command = exec.CommandContext(ctx, "open", path)
	case "windows":
		command = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", path)
	}
	if err := command.Run(); err != nil {
		return fmt.Errorf("could not open it: %w", err)
	}
	return nil
}

func openFile(ctx context.Context, path string) error { return launch(ctx, path) }
