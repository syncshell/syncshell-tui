// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"image/color"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
)

// startMessages is what arrives while the TUI starts, in a likely order.
func startMessages(model Model, client *fakeClient) []tea.Msg {
	base := firstHydrationCmd(model.ctx, client, model.generation, model.hydrationID)().(hydrationMsg)
	details := base.rest().(hydrationMsg)
	folders := details.rest().(hydrationMsg)
	messages := []tea.Msg{tea.ColorProfileMsg{Profile: colorprofile.TrueColor}, tea.EnvMsg{}, spinner.TickMsg{}, tea.RawMsg{}, base, tea.ModeReportMsg{}}
	for slot := range 16 {
		messages = append(messages, uv.UnknownOscEvent(fmt.Sprintf("\x1b]4;%d;rgb:80/90/%02x\x07", slot, slot*16)))
	}
	return append(messages, details, tea.ForegroundColorMsg{Color: color.Black}, tea.FocusMsg{},
		tea.BackgroundColorMsg{Color: color.White}, folders, tea.KeyboardEnhancementsMsg{},
		folders.rest(), tea.KeyPressMsg{Code: 'l', Text: "l"}, tea.RawMsg{},
		uv.DarkColorSchemeEvent{}, tea.WindowSizeMsg{Width: 90, Height: 30}, reconcileMsg{})
}

// A screen that is returned again must be the one that would be drawn now, also
// when View is not called after every message.
func TestUnchangedScreenIsCurrent(t *testing.T) {
	t.Parallel()
	for _, every := range []int{1, 2, 3, 7} {
		model, client := hydratingModel(t)
		model.View()
		saved := 0
		for index, message := range startMessages(model, client) {
			next, _ := model.Update(message)
			model = next.(Model)
			if index%every != 0 {
				continue
			}
			if model.unchanged && model.screen.current {
				saved++
				drawn := model.screen.view
				model.screen.view.Content = "kept"
				if model.View().Content != "kept" {
					t.Fatalf("%T changed nothing, but the screen was drawn again", message)
				}
				model.screen.view = drawn
			}
			fresh := model
			fresh.unchanged, fresh.screen = false, &drawnScreen{}
			if got, want := model.View().Content, fresh.View().Content; got != want {
				t.Fatalf("View every %d messages: outdated after %d, %T:\n%s\nwant:\n%s", every, index, message, got, want)
			}
		}
		if every == 1 && saved < 22 {
			t.Errorf("only %d redraws saved", saved)
		}
	}
}
