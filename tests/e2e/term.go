//go:build e2e

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/charmbracelet/x/xpty"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// keys maps step names to the bytes a terminal sends; anything else is typed
// as is.
var keys = map[string]string{
	"enter": "\r", "esc": "\x1b", "tab": "\t", "shift+tab": "\x1b[Z", "space": " ",
	"up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D",
	"backspace": "\x7f", "ctrl+p": "\x10", "ctrl+c": "\x03", "ctrl+s": "\x13", "ctrl+u": "\x15",
}

// term drives the TUI and keeps its screen in an emulator. The TUI runs in
// the harness's own PTY, or behind a relay in a live window (live.go).
type term struct {
	io   io.ReadWriteCloser
	stop func()
	mu   sync.Mutex
	emu  *vt.Emulator
}

func startTerm(cols, rows int, palette string, env []string, name string, args ...string) (*term, error) {
	pty, err := xpty.NewPty(cols, rows)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(name, args...)
	cmd.Env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
	t := &term{io: pty, emu: vt.NewEmulator(cols, rows), stop: func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}}
	// Before the TUI starts, so its color queries already get the theme.
	if palette != "" {
		if err := t.usePalette(palette); err != nil {
			pty.Close()
			return nil, err
		}
	}
	if err := pty.Start(cmd); err != nil {
		pty.Close()
		return nil, err
	}
	// The emulator answers terminal queries, such as the background color.
	t.feed(pty)
	return t, nil
}

// feed copies TUI output into the emulator and the emulator's answers to
// answers; a live terminal answers for itself, so its emulator's are dropped.
func (t *term) feed(answers io.Writer) {
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := t.io.Read(buf)
			if n > 0 {
				t.mu.Lock()
				_, _ = t.emu.Write(buf[:n])
				t.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() { _, _ = io.Copy(answers, t.emu) }()
}

func (t *term) key(name string) error {
	text, ok := keys[name]
	if !ok {
		text = name
	}
	_, err := t.io.Write([]byte(text))
	// A bare ESC directly followed by a key reads as alt+key, so keys are
	// paced like typing, with a longer gap after ESC.
	time.Sleep(map[bool]time.Duration{true: 150, false: 40}[text == "\x1b"] * time.Millisecond)
	return err
}

func (t *term) text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(t.emu.String(), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

func (t *term) waitText(pattern string, timeout time.Duration) error {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return err
	}
	for deadline := time.Now().Add(timeout); ; time.Sleep(100 * time.Millisecond) {
		if re.MatchString(t.text()) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%q not on screen after %s", pattern, timeout)
		}
	}
}

var marked = regexp.MustCompile(`(?m)^\s*[>▸►] .*`)

// menuKeys is the footer of a menu; the details have no esc.
var menuKeys = regexp.MustCompile(`\[esc\] ?back.*\[enter\] ?choose`)

// openMenu presses a menu's key and waits until the menu is there: a key sent
// before would move in it unseen.
func (t *term) openMenu(key string) error {
	if err := t.key(key); err != nil {
		return err
	}
	return t.waitText(menuKeys.String(), 10*time.Second)
}

// selectEntry moves until the line marked "> " (menus) or "▸ "
// (forms, lists) matches pattern.
func (t *term) selectEntry(pattern string) error {
	re, err := regexp.Compile(`(?m)^\s*[>▸►] ` + pattern)
	if err != nil {
		return err
	}
	// A form that still loads would take the key later, unseen.
	if err := t.waitText(marked.String(), 10*time.Second); err != nil {
		return err
	}
	// Down first, then back up past the start, for a target above the cursor.
	for i := range 80 {
		before := t.text()
		if re.MatchString(before) {
			return nil
		}
		if err := t.key(map[bool]string{true: "down", false: "up"}[i < 40]); err != nil {
			return err
		}
		// The next key only when this one shows. A list of one never moves.
		t.waitChange(func() string { return marked.FindString(t.text()) }, marked.FindString(before))
	}
	return fmt.Errorf("no menu entry %q", pattern)
}

// leave presses esc and waits until that shows: read together with the next
// key it would be alt+key.
func (t *term) leave() error {
	before := t.text()
	err := t.key("esc")
	t.waitChange(t.text, before)
	return err
}

// waitChange waits until look differs from before, for a second at most, as
// some keys change nothing.
func (t *term) waitChange(look func() string, before string) {
	for deadline := time.Now().Add(time.Second); look() == before && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
}

// shot waits for two equal frames, then saves the text and a PNG of the cells.
func (t *term) shot(base string, face font.Face) error {
	frame := t.text()
	for i := 0; i < 20; i++ {
		time.Sleep(150 * time.Millisecond)
		next := t.text()
		if next == frame {
			break
		}
		frame = next
	}
	if err := os.WriteFile(base+".txt", []byte(frame+"\n"), 0o644); err != nil {
		return err
	}
	return t.png(base+".png", face)
}

func (t *term) png(path string, face font.Face) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	metrics := face.Metrics()
	cw := font.MeasureString(face, "M").Ceil()
	ch := metrics.Height.Ceil()
	img := image.NewRGBA(image.Rect(0, 0, cw*t.emu.Width(), ch*t.emu.Height()))
	draw.Draw(img, img.Bounds(), image.NewUniform(t.emu.BackgroundColor()), image.Point{}, draw.Src)
	for y := 0; y < t.emu.Height(); y++ {
		for x := 0; x < t.emu.Width(); x++ {
			cell := t.emu.CellAt(x, y)
			if cell == nil || cell.Width == 0 {
				continue
			}
			fg, bg := t.resolve(cell.Style.Fg, t.emu.ForegroundColor()), t.resolve(cell.Style.Bg, nil)
			if bg != nil {
				box := image.Rect(x*cw, y*ch, (x+cell.Width)*cw, (y+1)*ch)
				draw.Draw(img, box, image.NewUniform(bg), image.Point{}, draw.Src)
			}
			if arms, ok := boxArms[cell.Content]; ok {
				drawBox(img, image.Rect(x*cw, y*ch, (x+1)*cw, (y+1)*ch), arms, fg)
				continue
			}
			d := font.Drawer{Dst: img, Src: image.NewUniform(fg), Face: face,
				Dot: fixed.P(x*cw, y*ch+metrics.Ascent.Ceil())}
			d.DrawString(cell.Content)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return png.Encode(file, img)
}

// boxArms lists which edges a light box-drawing glyph reaches; drawn as
// lines they join across cells, which font glyphs often do not.
var boxArms = map[string]string{"─": "lr", "│": "ud", "┌": "rd", "┐": "ld", "└": "ur", "┘": "ul",
	"├": "udr", "┤": "udl", "┬": "lrd", "┴": "lru", "┼": "udlr"}

func drawBox(img draw.Image, r image.Rectangle, arms string, c color.Color) {
	mid := r.Min.Add(r.Size().Div(2))
	paint := image.NewUniform(c)
	for _, arm := range arms {
		line := map[rune]image.Rectangle{
			'l': image.Rect(r.Min.X, mid.Y, mid.X+1, mid.Y+1), 'r': image.Rect(mid.X, mid.Y, r.Max.X, mid.Y+1),
			'u': image.Rect(mid.X, r.Min.Y, mid.X+1, mid.Y+1), 'd': image.Rect(mid.X, mid.Y, mid.X+1, r.Max.Y),
		}[arm]
		draw.Draw(img, line, paint, image.Point{}, draw.Src)
	}
}

// resolve maps palette colors through the emulator, so a loaded theme
// palette shows in the PNG.
func (t *term) resolve(c, fallback color.Color) color.Color {
	switch c := c.(type) {
	case nil:
		return fallback
	case ansi.BasicColor:
		return t.emu.IndexedColor(int(c))
	case ansi.IndexedColor:
		return t.emu.IndexedColor(int(c))
	}
	return c
}

// usePalette loads an Alacritty theme file, the format Omarchy themes ship.
func (t *term) usePalette(path string) error {
	var theme struct {
		Colors struct {
			Primary        struct{ Background, Foreground string }
			Normal, Bright map[string]string
		}
	}
	if _, err := toml.DecodeFile(path, &theme); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emu.SetDefaultBackgroundColor(hexColor(theme.Colors.Primary.Background))
	t.emu.SetDefaultForegroundColor(hexColor(theme.Colors.Primary.Foreground))
	for i, name := range []string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"} {
		t.emu.SetIndexedColor(i, hexColor(theme.Colors.Normal[name]))
		t.emu.SetIndexedColor(i+8, hexColor(theme.Colors.Bright[name]))
	}
	return nil
}

func hexColor(hex string) color.Color {
	var r, g, b uint8
	_, _ = fmt.Sscanf(strings.TrimPrefix(hex, "#"), "%02x%02x%02x", &r, &g, &b)
	return color.RGBA{r, g, b, 0xff}
}

func (t *term) close() {
	_ = t.key("ctrl+c")
	time.Sleep(300 * time.Millisecond)
	t.stop()
	t.io.Close()
}

// loadFace prefers a real monospace font so glyph problems show in the PNG:
// SYNCSHELL_E2E_FONT, else fontconfig's monospace; the built-in face covers
// ASCII only.
func loadFace() font.Face {
	path := os.Getenv("SYNCSHELL_E2E_FONT")
	if out, err := exec.Command("fc-match", "-f", "%{file}", "monospace").Output(); path == "" && err == nil {
		path = string(out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return basicfont.Face7x13
	}
	parsed, err := opentype.Parse(raw)
	if err != nil {
		return basicfont.Face7x13
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 14, DPI: 96})
	if err != nil {
		return basicfont.Face7x13
	}
	return face
}
