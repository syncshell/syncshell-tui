// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"image/color"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// themeSource is what a theme starts from: the terminal's answer, a theme file
// or an assumed background. All of them go through the same calculation, so
// each one stays readable. A nil color is not known.
type themeSource struct {
	background color.Color
	text       color.Color
	ansi       [16]color.Color
	accent     color.Color // only a file names these two
	selection  color.Color
	paint      bool // the TUI draws background and text itself
}

// Contrast ratios after WCAG: 4.5 is its minimum for text, 3 for large text
// and symbols. With the terminal's own 16 colors 4.5 often cannot be had.
const (
	textContrast  = 4.5
	basicContrast = 3
	lineContrast  = 1.6
	rowContrast   = 1.35
)

// The numbers of the terminal's own colors; the bright ones
// follow 8 later.
const (
	slotRed = 1 + iota
	slotGreen
	slotYellow
	slotBlue
	slotMagenta
	slotCyan
	slotGray = 8
)

// standardHues stand in for a terminal that names only its background.
var standardHues = map[int]color.Color{
	slotRed: rgb("#d0453b"), slotGreen: rgb("#2f9e5b"), slotYellow: rgb("#c08a1e"),
	slotBlue: rgb("#3f7fe0"), slotMagenta: rgb("#a858c4"), slotCyan: rgb("#2596a5"),
}

func rgb(hex string) color.Color {
	value, err := colorful.Hex(hex)
	if err != nil {
		return nil
	}
	return exact(value)
}

// exact rounds to the 8 bits a terminal takes. Lip Gloss reads a channel just
// above zero as an 8-bit one: without this a dark green came out orange.
func exact(value colorful.Color) color.Color {
	red, green, blue := value.Clamped().RGB255()
	return color.RGBA{R: red, G: green, B: blue, A: 0xff}
}

// palette gives each role its color for what the terminal can show.
func (s themeSource) palette(profile colorprofile.Profile) palette {
	switch {
	case profile <= colorprofile.ASCII:
		return palette{}
	case profile == colorprofile.ANSI || s.background == nil:
		return s.basicPalette()
	}
	surface := s.background // exact, unless the TUI paints it
	if s.paint {
		surface = profile.Convert(surface)
	}
	ink := s.text
	if ink == nil {
		ink = opposite(surface)
	}
	hue := func(slot int) color.Color {
		if s.ansi[slot] != nil {
			return s.ansi[slot]
		}
		return standardHues[slot]
	}
	role := func(start color.Color) color.Color {
		return readable(start, surface, textContrast, profile)
	}
	first := func(named, other color.Color) color.Color {
		if named != nil {
			return named
		}
		return other
	}
	result := palette{
		accent:    role(first(s.accent, hue(slotCyan))),
		info:      role(hue(slotCyan)),
		success:   role(hue(slotGreen)),
		warning:   role(hue(slotYellow)),
		danger:    role(hue(slotRed)),
		magenta:   role(hue(slotMagenta)),
		separator: readable(blend(surface, ink, .2), surface, lineContrast, profile),
	}
	// Secondary text is never stronger than the text itself. Some themes keep
	// quite another color under the number of gray.
	gray, strongest := s.ansi[slotGray], contrast(ink, surface)
	if gray == nil || contrast(gray, surface) >= strongest {
		gray = blend(surface, ink, .55)
	}
	result.muted = readable(gray, surface, min(textContrast, strongest), profile)
	result.onAccent = readable(surface, result.accent, textContrast, profile)
	result.selected = row(s.selection, surface, hue(slotBlue), profile)
	result.selectedText = readable(ink, result.selected, textContrast, profile)
	if s.paint {
		result.background, result.text = surface, role(ink)
	}
	return result
}

// basicPalette uses the terminal's own colors by number. It takes only those
// that can be read on the background; without a known background it takes the
// plain ones, and nothing that would have to be guessed. A color left out is
// the terminal's own text color.
func (s themeSource) basicPalette() palette {
	pick := func(want float64, slots ...int) color.Color {
		for _, slot := range slots {
			if s.ansi[slot] != nil && contrast(s.ansi[slot], s.background) >= want {
				return ansi.BasicColor(slot) //nolint:gosec
			}
		}
		return nil
	}
	if s.background == nil {
		pick = func(want float64, slots ...int) color.Color {
			if want < basicContrast || slots[0] == slotGray {
				return nil
			}
			return ansi.BasicColor(slots[0]) //nolint:gosec
		}
	}
	quiet := pick(basicContrast, slotGray, 7)
	if slot, ok := quiet.(ansi.BasicColor); ok && s.text != nil && s.ansi[slot] != nil &&
		contrast(s.ansi[slot], s.background) > contrast(s.text, s.background) {
		quiet = nil // stronger than the text itself
	}
	return palette{
		basic:     true,
		accent:    pick(basicContrast, slotCyan, slotCyan+8, slotBlue, slotBlue+8),
		info:      pick(basicContrast, slotCyan, slotCyan+8),
		success:   pick(basicContrast, slotGreen, slotGreen+8),
		warning:   pick(basicContrast, slotYellow, slotYellow+8),
		danger:    pick(basicContrast, slotRed, slotRed+8),
		magenta:   pick(basicContrast, slotMagenta, slotMagenta+8),
		muted:     quiet,
		separator: pick(lineContrast, slotGray, 7),
	}
}

// readable keeps the hue and makes the color lighter or darker only as far as
// the contrast on its surface needs, measured as the terminal will show it.
func readable(start, surface color.Color, want float64, profile colorprofile.Profile) color.Color {
	if shown := profile.Convert(start); contrast(shown, surface) >= want {
		return shown
	}
	lightness, chroma, hue := solid(start).OkLch()
	end := opposite(surface)
	goal, _, _ := solid(end).OkLch()
	const steps = 32
	for step := range steps {
		way := float64(step+1) / steps
		shown := profile.Convert(exact(colorful.OkLch(
			lightness+(goal-lightness)*way, chroma*(1-way/2), hue)))
		if contrast(shown, surface) >= want {
			return shown
		}
	}
	return profile.Convert(end)
}

// row is the background of the selected line: the theme's own, or a tint that
// is strong enough to be seen.
func row(named, surface, tint color.Color, profile colorprofile.Profile) color.Color {
	if named != nil {
		if shown := profile.Convert(named); contrast(shown, surface) > 1.1 {
			return shown
		}
	}
	var shown color.Color
	for amount := .25; amount <= .8; amount += .05 {
		shown = profile.Convert(blend(surface, tint, amount))
		if contrast(shown, surface) >= rowContrast {
			break
		}
	}
	return shown
}

func solid(value color.Color) colorful.Color {
	result, _ := colorful.MakeColor(value)
	return result
}

func blend(from, to color.Color, amount float64) color.Color {
	return exact(solid(from).BlendRgb(solid(to), amount))
}

// opposite is black or white, whichever stands out more.
func opposite(surface color.Color) color.Color {
	black, white := color.Color(color.RGBA{A: 0xff}), color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	if contrast(black, surface) > contrast(white, surface) {
		return black
	}
	return white
}

// contrast is the ratio defined by WCAG, from 1 to 21.
func contrast(one, other color.Color) float64 {
	luminance := func(value color.Color) float64 {
		red, green, blue := solid(value).LinearRgb()
		return .2126*red + .7152*green + .0722*blue
	}
	a, b := luminance(one), luminance(other)
	return (max(a, b) + .05) / (min(a, b) + .05)
}
