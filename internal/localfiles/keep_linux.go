// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

//go:build linux

package localfiles

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/syncshell/syncshell-tui/internal/conflicts"
)

// TrashDirectory is the trash of the user, as file managers know it.
func TrashDirectory() (string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "Trash"), nil
}

// Keep ends a conflict: the version at kept gets the name of the file, and all
// others go to the trash. Nothing happens if one of them changed meanwhile.
func Keep(root, home, trash string, group conflicts.Group, kept string) error {
	root, err := localFolderPath(root, home)
	if err != nil {
		return err
	}
	if group.Current == nil || group.Current.Path != group.Path || !filepath.IsLocal(filepath.FromSlash(group.Path)) {
		return errors.New("the current file is missing; recheck the list")
	}
	directory := filepath.Dir(filepath.FromSlash(group.Path))
	fd, err := openDirectory(root, directory)
	if err != nil {
		return fmt.Errorf("folder is unavailable to this terminal: %w", err)
	}
	defer unix.Close(fd)
	known, alike := kept == group.Path, false
	if err := unchanged(fd, *group.Current); err != nil {
		return err
	}
	for _, file := range group.Copies {
		if conflicts.OriginalPath(file.Path) != group.Path {
			return errors.New("file is not part of the selected conflict")
		}
		if err := unchanged(fd, file); err != nil {
			return err
		}
		if file.Path == kept {
			known, alike = true, looksAlike(file, *group.Current)
		}
	}
	if !known {
		return errors.New("file is not part of the selected conflict")
	}
	for _, part := range []string{"files", "info"} {
		if err := os.MkdirAll(filepath.Join(trash, part), 0o700); err != nil {
			return fmt.Errorf("no trash to move files to: %w", err)
		}
	}
	if alike {
		now := []unix.Timespec{{Nsec: unix.UTIME_OMIT}, {Nsec: unix.UTIME_NOW}}
		if err := unix.UtimesNanoAt(fd, filepath.Base(filepath.FromSlash(kept)), now, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return fmt.Errorf("could not give the kept version a new time: %w", err)
		}
	}
	if kept != group.Path {
		// Both change names at once: Syncthing must never see the file missing,
		// and until the trash has the old one it is just the copy.
		if err := unix.Renameat2(fd, filepath.Base(filepath.FromSlash(kept)), fd,
			filepath.Base(filepath.FromSlash(group.Path)), unix.RENAME_EXCHANGE); err != nil {
			return fmt.Errorf("could not swap the two versions: %w", err)
		}
	}
	for _, file := range group.Copies {
		name := filepath.Base(filepath.FromSlash(file.Path))
		if err := moveToTrash(fd, filepath.Join(root, directory), name, trash); err != nil {
			return fmt.Errorf("could not move %s to the trash: %w", name, err)
		}
	}
	return nil
}

// looksAlike reports that a scan would take one file for the other: Syncthing
// compares only size and time, on some file systems within two seconds.
func looksAlike(one, other conflicts.File) bool {
	return one.Bytes == other.Bytes && one.Modified.Sub(other.Modified).Abs() <= 2*time.Second
}

// unchanged reports whether a file is still the one that the user saw.
func unchanged(fd int, file conflicts.File) error {
	var status unix.Stat_t
	if err := unix.Fstatat(fd, filepath.Base(filepath.FromSlash(file.Path)), &status,
		unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return errors.New("file is no longer available locally; recheck the list")
	}
	if status.Mode&unix.S_IFMT != unix.S_IFREG {
		return errors.New("local actions require a regular file without symlinks")
	}
	// Timespec.Unix widens the fields, which are 32-bit on some architectures.
	seconds, nanoseconds := status.Mtim.Unix()
	if status.Size != file.Bytes || seconds != file.Modified.Unix() ||
		nanoseconds != int64(file.Modified.Nanosecond()) {
		return errors.New("a version of this file changed; recheck the list")
	}
	return nil
}

// moveToTrash follows the trash specification of freedesktop.org, so that every
// file manager can put the file back.
func moveToTrash(fd int, directory, name, trash string) error {
	origin := (&url.URL{Path: filepath.Join(directory, name)}).EscapedPath()
	about := "[Trash Info]\nPath=" + origin + "\nDeletionDate=" + time.Now().Format("2006-01-02T15:04:05") + "\n"
	short := name
	if len(short) > 200 { // room for a number and .trashinfo
		short = strings.ToValidUTF8(short[:200], "")
	}
	for number := 1; number < 1000; number++ {
		as := short
		if number > 1 {
			as = fmt.Sprintf("%s.%d", short, number)
		}
		info := filepath.Join(trash, "info", as+".trashinfo")
		file, err := os.OpenFile(info, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = file.WriteString(about)
		if err = errors.Join(err, file.Close()); err == nil {
			target := filepath.Join(trash, "files", as)
			err = unix.Renameat2(fd, name, unix.AT_FDCWD, target, unix.RENAME_NOREPLACE)
			if errors.Is(err, unix.EXDEV) { // another disk or subvolume
				err = moveByCopy(fd, name, target)
			}
		}
		if err == nil {
			return nil
		}
		_ = os.Remove(info)
		if !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	return errors.New("the trash has too many files of this name")
}

// moveByCopy removes the file only once its copy is on the disk.
func moveByCopy(fd int, name, target string) (err error) {
	opened, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	source := os.NewFile(uintptr(opened), name)
	defer source.Close()
	before, err := source.Stat()
	if err != nil {
		return err
	}
	copied, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(target)
		}
	}()
	_, err = io.Copy(copied, source)
	if err = errors.Join(err, copied.Chmod(before.Mode().Perm()), copied.Sync(), copied.Close()); err != nil {
		return err
	}
	if err = os.Chtimes(target, time.Now(), before.ModTime()); err != nil {
		return err
	}
	after, err := source.Stat()
	if err != nil {
		return err
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return errors.New("it changed while it was copied")
	}
	return unix.Unlinkat(fd, name, 0)
}
