// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build linux

package localfiles

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/syncshell/syncshell-tui/internal/conflicts"
)

// Verify proves that the selected API belongs to a same-user local daemon.
func Verify(ctx context.Context, instance Instance) Capabilities {
	if !instance.Local() || instance.ConfigPath() == "" {
		return Capabilities{Reason: "local actions require a selected local config file"}
	}
	paths, err := instance.SystemPaths(ctx)
	if err != nil {
		return Capabilities{Reason: err.Error()}
	}
	selected, selectedErr := filepath.EvalSymlinks(instance.ConfigPath())
	reported, reportedErr := filepath.EvalSymlinks(paths.Config)
	if selectedErr != nil || reportedErr != nil || selected != reported {
		return Capabilities{Reason: "local Syncthing configuration could not be verified"}
	}
	endpoint, err := url.Parse(instance.Endpoint())
	if err != nil {
		return Capabilities{Reason: "local Syncthing listener could not be verified"}
	}
	switch endpoint.Scheme {
	case "http", "https":
		port, portErr := strconv.Atoi(endpoint.Port())
		if portErr != nil || !localProcess(endpoint.Hostname(), port) {
			return Capabilities{Reason: "API listener is not a same-user local Syncthing process"}
		}
	case "unix", "unixs":
		info, statErr := os.Lstat(endpoint.Path)
		stat, ok := infoSys(info)
		if statErr != nil || !ok || info.Mode()&os.ModeSocket == 0 ||
			stat.Uid != uint32(os.Geteuid()) || !localUnixProcess(endpoint.Path) {
			return Capabilities{Reason: "Unix API socket is not owned by a same-user local Syncthing process"}
		}
	default:
		return Capabilities{Reason: "local Syncthing listener scheme is unsupported"}
	}
	_, openErr := exec.LookPath("xdg-open")
	graphical := os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	open := openErr == nil && graphical
	reason := ""
	if !open {
		reason = "graphical directory opening is unavailable"
	}
	return Capabilities{Restore: true, Open: open, Reason: reason}
}

func infoSys(info os.FileInfo) (*syscall.Stat_t, bool) {
	if info == nil {
		return nil, false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return stat, ok
}

// Restore renames one unchanged conflict copy without replacing an original.
func Restore(root, home string, group conflicts.Group, file conflicts.File) error {
	root, err := localFolderPath(root, home)
	if err != nil {
		return err
	}
	original := filepath.FromSlash(group.Path)
	conflict := filepath.FromSlash(file.Path)
	if !filepath.IsLocal(original) || !filepath.IsLocal(conflict) ||
		conflicts.OriginalPath(file.Path) != group.Path {
		return errors.New("file is not part of the selected conflict")
	}
	fd, err := openDirectory(root, filepath.Dir(conflict))
	if err != nil {
		return fmt.Errorf("folder is unavailable to this terminal: %w", err)
	}
	defer unix.Close(fd)
	var status unix.Stat_t
	if err := unix.Fstatat(fd, filepath.Base(conflict), &status,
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
		return errors.New("the conflict file changed; recheck before restoring")
	}
	if err := unix.Renameat2(fd, filepath.Base(conflict), fd,
		filepath.Base(original), unix.RENAME_NOREPLACE); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return errors.New("the original name already exists; no file was replaced")
		}
		return fmt.Errorf("could not restore the conflict file: %w", err)
	}
	return nil
}

// OpenDirectory asks the graphical desktop to show a conflict's directory.
func OpenDirectory(ctx context.Context, root, home, relativePath string) error {
	root, err := localFolderPath(root, home)
	if err != nil {
		return err
	}
	relative := filepath.FromSlash(relativePath)
	if !filepath.IsLocal(relative) {
		return errors.New("conflict directory is outside the selected folder")
	}
	fd, err := openDirectory(root, filepath.Dir(relative))
	if err != nil {
		return fmt.Errorf("conflict directory is unavailable: %w", err)
	}
	defer unix.Close(fd)
	// The real path, not the descriptor: a file manager that already runs is
	// another process, where "/proc/self/fd/3" is something else or nothing.
	directory, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
	if err != nil {
		return fmt.Errorf("conflict directory is unavailable: %w", err)
	}
	if err := exec.CommandContext(ctx, "xdg-open", directory).Run(); err != nil {
		return fmt.Errorf("could not open conflict directory: %w", err)
	}
	return nil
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

func openDirectory(root, relative string) (int, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	for part := range strings.SplitSeq(filepath.Join(root, relative), "/") {
		if part == "" || part == "." {
			continue
		}
		next, openErr := unix.Openat(fd, part,
			unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		unix.Close(fd)
		if openErr != nil {
			return -1, openErr
		}
		fd = next
	}
	return fd, nil
}

func localProcess(host string, port int) bool {
	return processOwnsSocket(listeningSockets(host, port))
}

func localUnixProcess(path string) bool {
	data, _ := os.ReadFile("/proc/net/unix")
	sockets := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 8 && fields[len(fields)-1] == path {
			sockets["socket:["+fields[6]+"]"] = true
		}
	}
	return processOwnsSocket(sockets)
}

func processOwnsSocket(sockets map[string]bool) bool {
	if len(sockets) == 0 {
		return false
	}
	entries, _ := os.ReadDir("/proc")
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err == nil && matchesSyncthing(pid, sockets) {
			return true
		}
	}
	return false
}

func listeningSockets(host string, port int) map[string]bool {
	sockets := make(map[string]bool)
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, _ := os.ReadFile(table)
		for line := range strings.SplitSeq(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 10 || fields[3] != "0A" {
				continue
			}
			address, hexPort, _ := strings.Cut(fields[1], ":")
			value, parseErr := strconv.ParseInt(hexPort, 16, 32)
			if parseErr == nil && int(value) == port && listenerAddress(address, host) {
				sockets["socket:["+fields[9]+"]"] = true
			}
		}
	}
	return sockets
}

func listenerAddress(encoded, host string) bool {
	address, err := hex.DecodeString(encoded)
	if err != nil || len(address) != 4 && len(address) != 16 {
		return false
	}
	for offset := 0; offset < len(address); offset += 4 {
		value := binary.NativeEndian.Uint32(address[offset:])
		binary.BigEndian.PutUint32(address[offset:], value)
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	return net.IP(address).IsUnspecified() || ip != nil && net.IP(address).Equal(ip)
}

func matchesSyncthing(pid int, sockets map[string]bool) bool {
	proc := "/proc/" + strconv.Itoa(pid)
	info, err := os.Stat(proc)
	stat, ok := infoSys(info)
	if err != nil || !ok || stat.Uid != uint32(os.Geteuid()) {
		return false
	}
	executable, err := os.Readlink(proc + "/exe")
	if err != nil || filepath.Base(executable) != "syncthing" {
		return false
	}
	for _, namespace := range []string{"mnt", "pid", "net"} {
		peer, peerErr := os.Readlink(proc + "/ns/" + namespace)
		self, selfErr := os.Readlink("/proc/self/ns/" + namespace)
		if peerErr != nil || selfErr != nil || peer != self {
			return false
		}
	}
	entries, _ := os.ReadDir(proc + "/fd")
	for _, entry := range entries {
		link, _ := os.Readlink(proc + "/fd/" + entry.Name())
		if sockets[link] {
			return true
		}
	}
	return false
}
