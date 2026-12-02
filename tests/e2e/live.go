//go:build e2e

package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	xterm "github.com/charmbracelet/x/term"
	"github.com/charmbracelet/x/vt"
	"github.com/charmbracelet/x/xpty"
)

const liveClass = "syncshell.e2e.live"

// live runs the TUI inside a real terminal window on the host's Hyprland
// desktop and captures that window with grim, so shots show the real font,
// theme and frame, and the real terminal answers the TUI's queries. A relay
// in the window passes keys and output over localhost: nothing is typed into
// whatever window has focus.
type live struct {
	env     []string
	cmd     *exec.Cmd
	dpmsOff bool
}

// startLive opens the window and returns the term attached to its relay.
func startLive(env []string, name string, args ...string) (*live, *term, error) {
	l := &live{env: desktopEnv()}
	monitors, err := l.hypr("monitors", "-j")
	if err != nil {
		return nil, nil, fmt.Errorf("live mode needs a Hyprland session: %w", err)
	}
	// A display that was off is switched back off afterwards.
	l.dpmsOff = strings.Contains(monitors, `"dpmsStatus": false`)
	_, _ = l.hypr("dispatch", `hl.dsp.dpms({ action = "on" })`)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	defer listener.Close()
	self, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	envFile := filepath.Join(os.TempDir(), "syncshell-tui-e2e.env")
	if err := os.WriteFile(envFile, []byte(strings.Join(env, "\x00")), 0o600); err != nil {
		return nil, nil, err
	}
	l.cmd = exec.Command("ghostty", append([]string{"--class=" + liveClass, "--font-size=8", "-e", self,
		"relay", listener.Addr().String(), envFile, name}, args...)...)
	l.cmd.Env = l.env
	if err := l.cmd.Start(); err != nil {
		return nil, nil, err
	}
	if err := l.place(); err != nil {
		l.close()
		return nil, nil, err
	}
	_ = listener.(*net.TCPListener).SetDeadline(time.Now().Add(15 * time.Second))
	conn, err := listener.Accept()
	if err != nil {
		l.close()
		return nil, nil, fmt.Errorf("relay never connected: %w", err)
	}
	var cols, rows int
	reader := bufio.NewReader(conn)
	if _, err := fmt.Fscanln(reader, &cols, &rows); err != nil {
		l.close()
		return nil, nil, err
	}
	t := &term{io: struct {
		io.Reader
		io.WriteCloser
	}{reader, conn}, emu: vt.NewEmulator(cols, rows), stop: func() {}}
	t.feed(io.Discard)
	return l, t, nil
}

// place floats, sizes and centers the window once it appears.
func (l *live) place() error {
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if _, err := l.geometry(); err == nil {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("live window never appeared")
		}
	}
	window := fmt.Sprintf(`window = "class:%s"`, liveClass)
	for _, dispatch := range []string{
		`hl.dsp.window.float({ action = "on", ` + window + ` })`,
		`hl.dsp.window.resize({ x = 1060, y = 640, exact = true, ` + window + ` })`,
		`hl.dsp.window.center({ ` + window + ` })`,
	} {
		if _, err := l.hypr("dispatch", dispatch); err != nil {
			return err
		}
	}
	return nil
}

// relay runs inside the live window: the TUI gets a PTY of the window's size,
// its output goes to the window and the harness, and input from both goes to
// the TUI. It waits for the window to be placed before reading the size.
func relay(addr, envFile, name string, args []string) error {
	time.Sleep(2 * time.Second)
	cols, rows, err := xterm.GetSize(os.Stdin.Fd())
	if err != nil {
		return err
	}
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	state, err := xterm.MakeRaw(os.Stdin.Fd())
	if err != nil {
		return err
	}
	defer xterm.Restore(os.Stdin.Fd(), state)
	pty, err := xpty.NewPty(cols, rows)
	if err != nil {
		return err
	}
	defer pty.Close()
	env, err := os.ReadFile(envFile)
	if err != nil {
		return err
	}
	cmd := exec.Command(name, args...)
	cmd.Env = append(strings.Split(string(env), "\x00"), "TERM=xterm-256color", "COLORTERM=truecolor")
	if err := pty.Start(cmd); err != nil {
		return err
	}
	fmt.Fprintln(conn, cols, rows)
	go func() { _, _ = io.Copy(pty, os.Stdin) }()
	go func() { _, _ = io.Copy(pty, conn); _ = cmd.Process.Kill() }()
	_, _ = io.Copy(io.MultiWriter(os.Stdout, conn), pty)
	return nil
}

func (l *live) hypr(args ...string) (string, error) {
	cmd := exec.Command("hyprctl", args...)
	cmd.Env = l.env
	out, err := cmd.Output()
	if err == nil && strings.HasPrefix(string(out), "error") {
		err = fmt.Errorf("hyprctl %v: %s", args, out)
	}
	return string(out), err
}

// geometry is the live window's position and size in grim's "X,Y WxH" form.
func (l *live) geometry() (string, error) {
	out, err := l.hypr("clients", "-j")
	if err != nil {
		return "", err
	}
	var clients []struct {
		Class    string
		At, Size [2]int
	}
	if err := json.Unmarshal([]byte(out), &clients); err != nil {
		return "", err
	}
	for _, c := range clients {
		if c.Class == liveClass {
			return fmt.Sprintf("%d,%d %dx%d", c.At[0], c.At[1], c.Size[0], c.Size[1]), nil
		}
	}
	return "", fmt.Errorf("no live window")
}

func (l *live) shot(path string) error {
	geometry, err := l.geometry()
	if err != nil {
		return err
	}
	cmd := exec.Command("grim", "-g", geometry, path)
	cmd.Env = l.env
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("grim: %v: %s", err, out)
	}
	return nil
}

func (l *live) close() {
	if l.cmd != nil && l.cmd.Process != nil {
		_ = l.cmd.Process.Kill()
		_ = l.cmd.Wait()
	}
	if l.dpmsOff {
		_, _ = l.hypr("dispatch", `hl.dsp.dpms({ action = "off" })`)
	}
}

// desktopEnv reaches the logged-in Hyprland session, also from SSH.
func desktopEnv() []string {
	runtime := cmp.Or(os.Getenv("XDG_RUNTIME_DIR"), fmt.Sprintf("/run/user/%d", os.Getuid()))
	env := append(os.Environ(), "XDG_RUNTIME_DIR="+runtime)
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		if sockets, _ := filepath.Glob(filepath.Join(runtime, "wayland-[0-9]")); len(sockets) > 0 {
			env = append(env, "WAYLAND_DISPLAY="+filepath.Base(sockets[0]))
		}
	}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		if sessions, _ := filepath.Glob(filepath.Join(runtime, "hypr", "*")); len(sessions) > 0 {
			env = append(env, "HYPRLAND_INSTANCE_SIGNATURE="+filepath.Base(sessions[0]))
		}
	}
	return env
}
