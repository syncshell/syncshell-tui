// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build linux

package localfiles

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// TestMain makes a copy of this test program play the listening daemon: what
// Verify looks at is the program that owns the listener.
func TestMain(m *testing.M) {
	socket := os.Getenv("LOCALFILES_TEST_SOCKET")
	if socket == "" {
		os.Exit(m.Run())
	}
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	if _, err := net.Listen("unix", socket); err != nil {
		panic(err)
	}
	fmt.Println(tcp.Addr())
	_, _ = io.Copy(io.Discard, os.Stdin) // until the test is over
}

// listenAs runs a daemon whose program has that name and returns its address.
func listenAs(t *testing.T, name, socket string) string {
	t.Helper()
	program := filepath.Join(t.TempDir(), name)
	self, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, self, 0o700); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(program)
	command.Env = append(os.Environ(), "LOCALFILES_TEST_SOCKET="+socket)
	input, _ := command.StdinPipe()
	output, _ := command.StdoutPipe()
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { input.Close(); _ = command.Wait() })
	address, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(address)
}

type instance struct {
	endpoint, config, reported string
	remote                     bool
}

func (i instance) Endpoint() string   { return i.endpoint }
func (i instance) ConfigPath() string { return i.config }
func (i instance) Local() bool        { return !i.remote }
func (i instance) SystemPaths(context.Context) (syncthing.SystemPaths, error) {
	return syncthing.SystemPaths{Config: i.reported}, nil
}

// Files are touched only for a Syncthing of this user on this computer. A
// tunnel or a proxy to another one listens here too, but is not Syncthing.
func TestVerifyAcceptsOnlyTheLocalSyncthing(t *testing.T) {
	directory := t.TempDir()
	config, other := filepath.Join(directory, "config.xml"), filepath.Join(directory, "other.xml")
	for _, path := range []string{config, other} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	socket, tunnelSocket := filepath.Join(directory, "daemon.sock"), filepath.Join(directory, "tunnel.sock")
	daemon, tunnel := listenAs(t, "syncthing", socket), listenAs(t, "ssh", tunnelSocket)
	for name, test := range map[string]struct {
		instance instance
		want     bool
	}{
		"TCP":                  {instance{endpoint: "http://" + daemon, config: config, reported: config}, true},
		"Unix socket":          {instance{endpoint: "unix://" + socket, config: config, reported: config}, true},
		"remote":               {instance{endpoint: "http://" + daemon, config: config, reported: config, remote: true}, false},
		"other configuration":  {instance{endpoint: "http://" + daemon, config: config, reported: other}, false},
		"tunnel":               {instance{endpoint: "http://" + tunnel, config: config, reported: config}, false},
		"tunnel, Unix socket":  {instance{endpoint: "unix://" + tunnelSocket, config: config, reported: config}, false},
		"nothing listens here": {instance{endpoint: "http://127.0.0.1:1", config: config, reported: config}, false},
	} {
		if got := Verify(context.Background(), test.instance); got.Restore != test.want || !got.Restore && got.Reason == "" {
			t.Errorf("%s: %+v, want restore %t", name, got, test.want)
		}
	}
}
