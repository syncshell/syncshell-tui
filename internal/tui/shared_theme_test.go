// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

func TestFileThemeRestoresBackgroundAfterNestedStyles(t *testing.T) {
	t.Parallel()
	styles := newStyleSet(palette{background: rgb("#fafafa"), text: rgb("#202020")})
	content := styles.render(styles.info.Render("status") + " padding")
	reset := "\x1b[m"
	if styles.painted == "" {
		t.Fatal("file theme has no background sequence")
	}
	if resets, restored := strings.Count(content, reset),
		strings.Count(content, reset+styles.painted); restored != resets-1 {
		t.Fatalf("background restored %d times after %d resets: %q",
			restored, resets, content)
	}
	if !strings.HasSuffix(content, reset) {
		t.Fatalf("render leaves terminal background active: %q", content)
	}
}

func TestFileThemesPaintCompleteFrames(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		background string
		foreground string
	}{
		{"dark", "#101010", "#eeeeee"},
		{"light", "#fafafa", "#202020"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := New(context.Background(), &fakeClient{}, Options{
				Themes: &ThemeCatalog{active: resolvedTheme{file: &themeSource{
					background: rgb(test.background), text: rgb(test.foreground), paint: true,
				}}},
			})
			model, _ = model.update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
			model.width, model.height = 120, 40
			content := model.View().Content
			assertFrameGeometry(t, content, 120, 40)
			assertBackgroundContinuity(t, content, model.styles.painted)
		})
	}
}

func assertBackgroundContinuity(t *testing.T, content, background string) {
	t.Helper()
	if background == "" {
		t.Fatal("file theme has no background sequence")
	}
	body := strings.TrimSuffix(content, "\x1b[m")
	for _, reset := range []string{"\x1b[0m", "\x1b[m", "\x1b[49m"} {
		for offset := 0; ; {
			index := strings.Index(body[offset:], reset)
			if index < 0 {
				break
			}
			offset += index + len(reset)
			if !strings.HasPrefix(body[offset:], background) {
				t.Fatalf("background not restored after %q at byte %d", reset, offset)
			}
		}
	}
}

func TestAutomaticThemeLeavesBackgroundToTerminal(t *testing.T) {
	t.Parallel()
	source := themeSource{background: rgb("#101010")}
	styles := newStyleSet(source.palette(colorprofile.TrueColor))
	content := styles.render(styles.info.Render("status") + " padding")
	if styles.painted != "" || strings.Contains(content, "\x1b[48;") {
		t.Fatalf("automatic theme paints a background: %q", content)
	}
}

func TestModelsOwnIndependentThemeStyles(t *testing.T) {
	t.Parallel()
	themed := func(accent string) Model {
		model := New(context.Background(), &fakeClient{}, Options{Themes: &ThemeCatalog{
			active: resolvedTheme{file: &themeSource{background: rgb("#000000"), accent: rgb(accent), paint: true}},
		}})
		model, _ = model.update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
		return model
	}
	first := themed("#88aaff")
	before := first.styles.accent.Render("accent")
	second := themed("#abcdef")
	if before != first.styles.accent.Render("accent") {
		t.Fatal("creating a model changed another model's styles")
	}
	if before == second.styles.accent.Render("accent") {
		t.Fatal("models with different palettes rendered the same accent")
	}
}
