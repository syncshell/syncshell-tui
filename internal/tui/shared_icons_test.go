// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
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

func TestSemanticIconsUseThemeRoles(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	tests := []struct {
		name string
		want string
	}{
		{"folder", model.styles.warning.Render(model.icons.glyph("folder"))},
		{"lan", model.styles.success.Render(model.icons.glyph("lan"))},
		{"internet", model.styles.info.Render(model.icons.glyph("internet"))},
		{"relay", model.styles.magenta.Render(model.icons.glyph("relay"))},
		{"remote", model.styles.muted.Render(model.icons.glyph("remote"))},
		{"circle-alert", model.styles.danger.Render(model.icons.glyph("circle-alert"))},
	}
	for _, test := range tests {
		if got := model.icon(test.name); got != test.want {
			t.Errorf("icon %q = %q, want %q", test.name, got, test.want)
		}
	}
}
