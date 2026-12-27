// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

//go:build linux

package tui

import (
	"bytes"
	"context"
	"io"
	"os"
	"sync"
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
	ctx := t.Context()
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

// resizedWhileDrawing changes the terminal during its first view: after the
// program read the size and before it listens for changes.
type resizedWhileDrawing struct {
	Model
	resize func()
	sizes  chan<- tea.WindowSizeMsg
}

func (m resizedWhileDrawing) View() tea.View {
	m.resize()
	return m.Model.View()
}

func (m resizedWhileDrawing) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := message.(tea.WindowSizeMsg); ok {
		m.sizes <- size
	}
	updated, command := m.Model.Update(message)
	m.Model = updated.(Model)
	return m, command
}

func TestProgramLearnsASizeChangedDuringTheStart(t *testing.T) {
	master, terminal, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer terminal.Close()
	if err := pty.Setsize(terminal, &pty.Winsize{Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, master) }()
	sizes := make(chan tea.WindowSizeMsg, 16)
	var once sync.Once
	ctx, stop := context.WithCancel(t.Context())
	program := tea.NewProgram(resizedWhileDrawing{
		Model: New(ctx, &fakeClient{blockEvents: true, eventStarted: make(chan struct{}, 1)}, Options{}),
		resize: func() {
			once.Do(func() { _ = pty.Setsize(terminal, &pty.Winsize{Cols: 120, Rows: 40}) })
		},
		sizes: sizes,
	}, tea.WithInput(terminal), tea.WithOutput(terminal), tea.WithContext(ctx))
	done := make(chan struct{})
	go func() {
		_, _ = program.Run()
		close(done)
	}()
	defer func() {
		stop()
		<-done
	}()
	for timeout := time.After(3 * time.Second); ; {
		select {
		case size := <-sizes:
			if size.Width == 120 && size.Height == 40 {
				return
			}
		case <-timeout:
			t.Fatal("the program still draws for the size from before its first view")
		}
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
