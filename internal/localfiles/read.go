// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package localfiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// ErrTooLarge says that a file has more than the caller wants to read.
var ErrTooLarge = errors.New("this file is too large to show here")

// CanRead reports why the files of the instance cannot be read here, or nil.
// Unlike opening them, that needs no desktop.
func CanRead(ctx context.Context, instance Instance) error {
	capabilities := CanOpen(ctx, instance)
	if capabilities.Open || runtime.GOOS == "linux" && capabilities.Restore {
		return nil
	}
	return errors.New(capabilities.Reason)
}

// Read returns the content of a file in a folder.
func Read(root, home, relative string, limit int64) ([]byte, error) {
	content, err := ReadStart(root, home, relative, limit+1)
	if int64(len(content)) > limit {
		return nil, ErrTooLarge
	}
	return content, err
}

// ReadStart returns the first bytes of a file in a folder.
func ReadStart(root, home, relative string, count int64) ([]byte, error) {
	root, err := localFolderPath(root, home)
	if err != nil {
		return nil, err
	}
	within := filepath.FromSlash(relative)
	if !filepath.IsLocal(within) {
		return nil, errors.New("this path is outside the folder")
	}
	path, about, err := realItem(root, within)
	if err != nil {
		return nil, err
	}
	if !about.Mode().IsRegular() { // opening a pipe would wait forever
		return nil, errors.New("this is a link or a special file, not a file with content")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("this file cannot be read: %w", err)
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(about, opened) {
		return nil, errors.New("this file was just replaced; try again")
	}
	content, err := io.ReadAll(io.LimitReader(file, count))
	if err != nil {
		return nil, fmt.Errorf("this file cannot be read: %w", err)
	}
	return content, nil
}
