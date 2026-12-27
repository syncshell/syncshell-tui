// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"slices"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func iconNames() []string {
	names := make([]string, 0, len(iconRegistry))
	for name := range iconRegistry {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func TestIconProfilesAreCompleteAndBounded(t *testing.T) {
	t.Parallel()
	for _, profile := range []IconProfile{IconUnicode, IconNerd, IconASCII} {
		t.Run(string(profile), func(t *testing.T) {
			t.Parallel()
			set := newIconSet(profile)
			for _, name := range iconNames() {
				glyph := set.glyph(name)
				if glyph == "" {
					t.Errorf("icon %q is missing", name)
				}
				if width := ansi.StringWidth(glyph); width < 1 || width > 3 {
					t.Errorf("icon %q width = %d", name, width)
				}
			}
		})
	}
	if glyph := newIconSet(IconUnicode).glyph("missing"); glyph != "?" {
		t.Fatalf("missing icon = %q", glyph)
	}
}

func TestParseIconProfile(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"", "unicode", "nerd", "ascii"} {
		if _, err := ParseIconProfile(value); err != nil {
			t.Errorf("ParseIconProfile(%q): %v", value, err)
		}
	}
	if _, err := ParseIconProfile("emoji"); err == nil {
		t.Fatal("invalid icon profile was accepted")
	}
}

// A symbol of two columns moves the rest of its row. Unicode 16 made some wide
// that were not before.
func TestIconsTakeOneColumn(t *testing.T) {
	t.Parallel()
	for name, icon := range iconRegistry {
		for _, glyph := range []string{icon.unicode, icon.nerd, icon.ascii} {
			if width := ansi.StringWidth(glyph); width != 1 && name != "signal" {
				t.Errorf("%s: %q takes %d columns", name, glyph, width)
			}
		}
	}
}
