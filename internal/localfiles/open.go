// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package localfiles

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// ErrNoProgram says that the folder was opened instead of the file.
var ErrNoProgram = errors.New("no program is set for this kind of file; its folder was opened instead")

// errStarts refuses what would run instead of being shown. The files come from
// other devices.
var errStarts = errors.New("this file could start a program; its folder was opened instead")

// CanOpen tells whether this computer can show the files of the instance.
func CanOpen(ctx context.Context, instance Instance) Capabilities {
	if runtime.GOOS == "linux" {
		return Verify(ctx, instance)
	}
	if !instance.Local() || instance.ConfigPath() == "" {
		return Capabilities{Reason: "the files are on another computer"}
	}
	return Capabilities{Open: true}
}

// Open shows a file or a directory of a folder in the program that is meant for
// it. It reports ErrNoProgram or a similar error if only the folder was opened.
func Open(ctx context.Context, root, home, relative string) error {
	root, err := localFolderPath(root, home)
	if err != nil {
		return err
	}
	within := filepath.FromSlash(relative)
	if within == "" {
		within = "."
	}
	if !filepath.IsLocal(within) {
		return errors.New("this path is outside the folder")
	}
	path, about, err := realItem(root, within)
	if err != nil {
		return err
	}
	switch {
	case about.IsDir() && !startsProgram(path, true):
		return launch(ctx, path)
	case about.IsDir() || about.Mode().IsRegular() && startsProgram(path, false):
		return errors.Join(launch(ctx, filepath.Dir(path)), errStarts)
	case !about.Mode().IsRegular():
		return errors.New("this is a link or a special file, not a file with content")
	}
	return openFile(ctx, path)
}

// startsProgram knows the kinds of files that a system runs when they are
// opened. On Linux that is a .desktop file only: scripts open as text.
func startsProgram(path string, directory bool) bool {
	kinds := map[string][]string{
		"linux":   {".desktop"},
		"freebsd": {".desktop"},
		"darwin":  {".app", ".command", ".tool", ".terminal", ".workflow", ".action", ".pkg", ".mpkg", ".scpt", ".jar", ".webloc", ".inetloc"},
		"windows": {".exe", ".com", ".bat", ".cmd", ".ps1", ".psm1", ".vbs", ".vbe", ".js", ".jse", ".wsf", ".wsh", ".msc", ".msi", ".msp", ".scr",
			".hta", ".cpl", ".jar", ".reg", ".lnk", ".url", ".pif", ".application", ".gadget", ".appref-ms", ".settingcontent-ms"},
	}[runtime.GOOS]
	if directory && runtime.GOOS != "darwin" {
		return false
	}
	return slices.Contains(kinds, strings.ToLower(filepath.Ext(path)))
}

func localFolderPath(root, home string) (string, error) {
	if root == "~" || strings.HasPrefix(root, "~/") {
		root = filepath.Join(home, strings.TrimPrefix(root, "~"))
	}
	if !filepath.IsAbs(root) {
		return "", errors.New("local actions require an absolute Syncthing folder path")
	}
	return root, nil
}

// statItem looks at an item itself, not at what a link points to.
func statItem(root, within string) (string, os.FileInfo, error) {
	path := filepath.Join(root, within)
	about, err := os.Lstat(path)
	if err != nil {
		return "", nil, errors.New("this is not on this computer")
	}
	return path, about, nil
}
