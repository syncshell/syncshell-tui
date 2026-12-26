// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"os"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// terminalPalettes are the colors of common terminals and of Omarchy's themes.
func terminalPalettes(t *testing.T) map[string]themeSource {
	t.Helper()
	content, err := os.ReadFile("testdata/palettes.txt")
	if err != nil {
		t.Fatal(err)
	}
	result := make(map[string]themeSource)
	for line := range strings.Lines(string(content)) {
		fields := strings.Fields(line)
		if len(fields) != 19 || fields[0] == "#" {
			continue
		}
		source := themeSource{background: rgb(fields[1]), text: rgb(fields[2])}
		for slot := range source.ansi {
			source.ansi[slot] = rgb(fields[3+slot])
		}
		result[fields[0]] = source
	}
	if len(result) < 30 {
		t.Fatalf("only %d palettes", len(result))
	}
	return result
}

type shownPair struct {
	role          string
	text, surface color.Color
	want          float64
}

// Every role can be read on what is behind it, with every palette, from every
// source and for everything a terminal can show.
func TestEveryRoleCanBeRead(t *testing.T) {
	t.Parallel()
	for name, terminal := range terminalPalettes(t) {
		file := terminal
		file.paint, file.accent, file.selection = true, terminal.ansi[slotBlue], terminal.ansi[0]
		onlyBackground := themeSource{background: terminal.background}
		side := ThemeDark
		if solid(opposite(terminal.background)).R == 0 {
			side = ThemeLight
		}
		other := map[string]string{ThemeDark: ThemeLight, ThemeLight: ThemeDark}[side]
		silent := (&ThemeCatalog{active: resolvedTheme{id: side}}).source(themeSource{}, colorprofile.TrueColor)
		against := (&ThemeCatalog{active: resolvedTheme{id: other}}).source(terminal, colorprofile.TrueColor)
		for kind, source := range map[string]themeSource{
			"terminal": terminal, "file": file, "only background": onlyBackground, "silent " + side: silent, other + " on " + side: against,
		} {
			for _, profile := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.ANSI256, colorprofile.TrueColor} {
				if source.paint && profile == colorprofile.ANSI {
					continue // the TUI follows the terminal there
				}
				p := source.palette(profile)
				seen := func(value color.Color) color.Color {
					if basic, ok := value.(ansi.BasicColor); ok {
						return terminal.ansi[basic]
					}
					return value
				}
				behind := terminal.background
				if p.background != nil {
					behind = p.background
				}
				// The WCAG minimums in numbers: the constants of the code would
				// move along with a mistake in them.
				const text, symbols = 4.5, 3
				want := text
				if profile == colorprofile.ANSI {
					want = symbols
				}
				pairs := []shownPair{
					{"accent", p.accent, behind, want}, {"info", p.info, behind, want},
					{"success", p.success, behind, want}, {"warning", p.warning, behind, want},
					{"danger", p.danger, behind, want}, {"magenta", p.magenta, behind, want},
					{"muted", p.muted, behind, min(want, contrast(terminal.text, behind))},
					{"tab", p.onAccent, p.accent, text}, {"selected", p.selectedText, p.selected, text},
				}
				if p.background != nil {
					pairs = append(pairs, shownPair{"text", p.text, behind, text})
				}
				for _, pair := range pairs {
					if pair.text == nil || pair.surface == nil {
						continue // the terminal's own text color, or shown in reverse
					}
					if got := contrast(seen(pair.text), seen(pair.surface)); got < pair.want {
						t.Errorf("%s, %s, %v: %s has %.2f, want %.1f", name, kind, profile, pair.role, got, pair.want)
					}
				}
			}
		}
	}
}

// What is sent to the terminal is the color that was meant: green stays green
// and says "up to date" with every palette.
func TestRolesKeepTheirHueOnTheWire(t *testing.T) {
	t.Parallel()
	sent := regexp.MustCompile(`38;2;(\d+);(\d+);(\d+)`)
	sources := terminalPalettes(t)
	for name, screen := range ownScreens {
		sources[name] = screen
	}
	sources["gray"] = themeSource{background: rgb("#e4e6ea")}
	for name, source := range sources {
		styles := newStyleSet(source.palette(colorprofile.TrueColor))
		for slot, style := range map[int]lipgloss.Style{
			slotRed: styles.danger, slotGreen: styles.success, slotYellow: styles.warning, slotMagenta: styles.magenta, slotCyan: styles.info,
		} {
			start := source.ansi[slot]
			if start == nil {
				start = standardHues[slot]
			}
			var red, green, blue uint8
			found := sent.FindString(style.Render("x"))
			if _, err := fmt.Sscanf(found, "38;2;%d;%d;%d", &red, &green, &blue); err != nil {
				t.Fatalf("%s: no color in %q", name, style.Render("x"))
			}
			_, chroma, want := solid(start).OkLch()
			_, _, got := solid(color.RGBA{R: red, G: green, B: blue, A: 0xff}).OkLch()
			turn := math.Abs(math.Mod(got-want+540, 360) - 180)
			if chroma > .04 && turn > 30 {
				t.Errorf("%s: color %d turned by %.0f degrees to #%02x%02x%02x", name, slot, turn, red, green, blue)
			}
		}
	}
}

// Secondary text stays behind the text itself.
func TestMutedIsNotStrongerThanText(t *testing.T) {
	t.Parallel()
	for name, source := range terminalPalettes(t) {
		muted := source.palette(colorprofile.TrueColor).muted
		if got, text := contrast(muted, source.background), contrast(source.text, source.background); got > text*1.15 {
			t.Errorf("%s: muted %.1f, text %.1f", name, got, text)
		}
	}
}

// Colors that can be read already stay as the user's theme has them.
func TestReadableColorsStayAsTheyAre(t *testing.T) {
	t.Parallel()
	nord := terminalPalettes(t)["nord"]
	if got := nord.palette(colorprofile.TrueColor).warning; got != nord.ansi[slotYellow] {
		t.Errorf("warning %v, want nord's own yellow %v", got, nord.ansi[slotYellow])
	}
}

// Without an answer nothing is guessed: no black, no white, no bright color.
func TestSilentTerminalGetsNoGuess(t *testing.T) {
	t.Parallel()
	for _, profile := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.TrueColor} {
		p := themeSource{}.palette(profile)
		if p.text != nil || p.muted != nil || p.selected != nil || p.onAccent != nil || p.warning != ansi.BasicColor(slotYellow) {
			t.Errorf("%v: %+v", profile, p)
		}
		styles := newStyleSet(p)
		if got := styles.accent.Render("x") + styles.strong(styles.warning).Render("x"); strings.Contains(got, "\x1b[1") {
			t.Errorf("%v: bold turns a basic color into its bright one: %q", profile, got)
		}
	}
}

// The terminal's answers and its reports of a change restyle the TUI.
func TestTerminalAnswersRestyleTheTUI(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	answer := func(message tea.Msg) tea.Cmd {
		t.Helper()
		var command tea.Cmd
		var handled bool
		if model, command, handled = model.updateTerminalColors(message); !handled {
			t.Fatalf("%T was not taken", message)
		}
		return command
	}
	answer(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	before := model.styles.warning.Render("x")
	answer(uv.UnknownOscEvent("\x1b]4;3;rgb:ffff/ffff/0000\x07"))
	answer(uv.UnknownOscEvent("\x1b]4;4;rgb:0000/0000/eeee\x1b\\"))
	answer(tea.BackgroundColorMsg{Color: rgb("#ffffff")})
	onWhite := model.styles.warning.Render("x")
	answer(tea.BackgroundColorMsg{Color: rgb("#000000")})
	if onBlack := model.styles.warning.Render("x"); before == onWhite || onWhite == onBlack || !strings.Contains(onBlack, "255;255;0") {
		t.Errorf("no answer %q, white %q, black %q", before, onWhite, onBlack)
	}
	for _, message := range []tea.Msg{uv.LightColorSchemeEvent{}, tea.FocusMsg{}} {
		if answer(message) == nil {
			t.Errorf("%T asked for no colors", message)
		}
	}
	if _, _, handled := model.updateTerminalColors(uv.UnknownOscEvent("\x1b]7;file:///\x07")); handled {
		t.Error("another terminal message was taken for a color")
	}
}

// Dark and light follow a terminal that is so already, and paint their own
// background on every other one.
func TestDarkAndLight(t *testing.T) {
	t.Parallel()
	white, black := rgb("#ffffff"), rgb("#000000")
	catalog := &ThemeCatalog{active: resolvedTheme{id: ThemeLight}}
	for answered, want := range map[color.Color]color.Color{
		nil: ownScreens[ThemeLight].background, black: ownScreens[ThemeLight].background, white: white,
	} {
		got := catalog.source(themeSource{background: answered}, colorprofile.TrueColor)
		if got.background != want || got.paint != (want != white) {
			t.Errorf("answered %v: background %v, painted %v", answered, got.background, got.paint)
		}
	}
	if got := catalog.source(themeSource{background: black}, colorprofile.ANSI); got.background != black {
		t.Error("16 colors cannot show a background of our own")
	}
}

// Colors belong to the theme files: a fixed one elsewhere cannot follow the
// user's background. Input fields come with such colors of their own.
func TestNoFixedColorsOutsideTheTheme(t *testing.T) {
	t.Parallel()
	fixed := regexp.MustCompile(`lipgloss\.(Color|ANSIColor|NewStyle)\(|\.(Fore|Back)ground\(|text(input|area)\.New\(|\\x1b\[[34]`)
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		name := file.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "shared_theme") {
			continue
		}
		content, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if found := fixed.FindString(string(content)); found != "" {
			t.Errorf("%s uses %q; take a style of the theme", name, found)
		}
	}
}
