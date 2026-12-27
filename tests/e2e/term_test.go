//go:build e2e

package main

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/vt"
)

// slowMenu is a TUI that draws late: "a" opens a menu of Yes and No, and
// everything it does shows only after the delay.
type slowMenu struct {
	keys  chan string
	out   *io.PipeWriter
	in    *io.PipeReader
	delay time.Duration
	chose chan string
}

func (s *slowMenu) Read(p []byte) (int, error) { return s.in.Read(p) }
func (s *slowMenu) Close() error               { return s.out.Close() }
func (s *slowMenu) Write(p []byte) (int, error) {
	s.keys <- string(p)
	return len(p), nil
}

func (s *slowMenu) run() {
	entries, index, open := []string{"Yes", "No"}, 0, false
	draw := func() {
		text := "\x1b[2J\x1b[H ▸ a notice\r\n"
		if open {
			text = "\x1b[2J\x1b[H"
			for i, entry := range entries {
				text += map[bool]string{true: "> ", false: "  "}[i == index] + entry + "\r\n"
			}
			text += "Enter choose  Esc close"
		}
		fmt.Fprint(s.out, text)
	}
	draw()
	for key := range s.keys {
		time.Sleep(s.delay)
		switch key {
		case "a":
			open = true
		case keys["down"]:
			index = (index + 1) % len(entries)
		case keys["up"]:
			index = (index + len(entries) - 1) % len(entries)
		case keys["enter"]:
			s.chose <- entries[index]
			return
		}
		draw()
	}
}

func TestSelectWaitsForASlowScreen(t *testing.T) {
	t.Parallel()
	for _, delay := range []time.Duration{0, 100 * time.Millisecond, 400 * time.Millisecond} {
		for _, want := range []string{"Yes", "No"} {
			t.Run(strings.ToLower(want)+" after "+delay.String(), func(t *testing.T) {
				t.Parallel()
				in, out := io.Pipe()
				menu := &slowMenu{keys: make(chan string, 100), out: out, in: in, delay: delay, chose: make(chan string, 1)}
				screen := &term{io: menu, emu: vt.NewEmulator(40, 10), stop: func() {}}
				screen.feed(io.Discard)
				go menu.run()
				if err := runSteps(screen, nil, &world{a: &instance{}, b: &instance{}}, "", []string{"key a", "select " + want, "key enter"}, t.TempDir(), nil); err != nil {
					t.Fatal(err)
				}
				if got := <-menu.chose; got != want {
					t.Errorf("chose %s", got)
				}
			})
		}
	}
}
