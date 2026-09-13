// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

//go:build linux

package tui

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func TestProgramHandlesPTYResizeAndRestoresTerminal(t *testing.T) {
	master, terminal, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer terminal.Close()
	if err := pty.Setsize(terminal, &pty.Winsize{Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	before, err := unix.IoctlGetTermios(int(terminal.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &fakeClient{blockEvents: true, eventStarted: make(chan struct{}, 1)}
	program := tea.NewProgram(New(ctx, client, Options{}),
		tea.WithInput(terminal), tea.WithOutput(terminal))
	done := make(chan error, 1)
	go func() {
		_, runErr := program.Run()
		done <- runErr
	}()
	if err := waitForTerminalText(master, "Syncshell", 3*time.Second); err != nil {
		t.Fatal(err)
	}
	select {
	case <-client.eventStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("event poll did not start")
	}
	if _, err := master.Write([]byte("q")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("terminal program did not quit")
	}
	after, err := unix.IoctlGetTermios(int(terminal.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	if before.Lflag != after.Lflag || before.Iflag != after.Iflag || before.Oflag != after.Oflag {
		t.Fatalf("terminal flags were not restored: before=%#v after=%#v", before, after)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.eventMaximum != 1 || client.eventActive != 0 {
		t.Fatalf("event polls: maximum=%d active=%d", client.eventMaximum, client.eventActive)
	}
}

func waitForTerminalText(file *os.File, wanted string, timeout time.Duration) error {
	if err := file.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	var output bytes.Buffer
	buffer := make([]byte, 4096)
	for {
		count, err := file.Read(buffer)
		output.Write(buffer[:count])
		if bytes.Contains(output.Bytes(), []byte(wanted)) {
			return nil
		}
		if err != nil {
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return err
		}
	}
}
