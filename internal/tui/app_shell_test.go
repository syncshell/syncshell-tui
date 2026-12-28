// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestComputeLayout(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		width       int
		height      int
		mode        layoutMode
		bodyHeight  int
		masterWidth int
	}{
		{"wide", 120, 40, layoutWide, 33, 40},
		{"wide threshold", 90, 24, layoutWide, 17, 30},
		{"compact", 80, 24, layoutCompact, 17, 80},
		{"minimum", 60, 16, layoutCompact, 9, 60},
		{"too narrow", 59, 24, layoutTooSmall, 24, 0},
		{"too short", 80, 15, layoutTooSmall, 15, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			layout := computeLayout(test.width, test.height, true, false, 0)
			if layout.mode != test.mode || layout.bodyHeight != test.bodyHeight ||
				layout.masterWidth != test.masterWidth {
				t.Fatalf("layout = %#v", layout)
			}
			if layout.mode == layoutWide &&
				layout.masterWidth+layout.detailWidth+1 != test.width {
				t.Fatalf("pane widths = %#v", layout)
			}
		})
	}
}

func TestShellRendersInitialAndConnectedStates(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.width, model.height = 80, 24
	loading := ansi.Strip(model.View().Content)
	if !strings.Contains(loading, "Loading folders and devices") ||
		strings.Contains(loading, "No configured folders") {
		t.Fatalf("loading frame:\n%s", loading)
	}

	model.loading = false
	model.linkErr = errors.New("authentication failed")
	failure := ansi.Strip(model.View().Content)
	if !strings.Contains(failure, "Connection failed") ||
		!strings.Contains(failure, "r retry") {
		t.Fatalf("failure frame:\n%s", failure)
	}

	model.link = linkOnline
	model.err = nil
	model.updatedAt = time.Now()
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "Documents"}}
	model.keepSelections()
	connected := model.View().Content
	plain := ansi.Strip(connected)
	if !strings.Contains(plain, "OVERVIEW") ||
		!strings.Contains(plain, "[Files]   Folders (1)   Devices (0)") ||
		!strings.Contains(plain, "Documents") || strings.Contains(plain, "0 B") {
		t.Fatalf("connected frame:\n%s", connected)
	}
	assertFrameGeometry(t, connected, 80, 24)
}

func TestShellExposesTabsAndSanitizesDaemonText(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.width = 80
	model.height = 24
	model.folderID = "folder"
	model.snapshot = syncthing.Snapshot{
		Config: syncthing.Config{Folders: []syncthing.Folder{{
			ID:    "folder",
			Label: "unsafe\x1b[31m\nname",
		}}},
		FolderStatus: map[string]syncthing.FolderStatus{
			"folder": {State: "idle"},
		},
	}
	content := ansi.Strip(model.View().Content)
	for _, wanted := range []string{
		"OVERVIEW", "RESOLVE SYNC CONFLICTS", "NOTIFICATIONS", "unsafe [31m name",
	} {
		if !strings.Contains(content, wanted) {
			t.Errorf("view does not contain %q:\n%s", wanted, content)
		}
	}
}

func TestNarrowViewsKeepSelectionVisible(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.width = 80
	model.height = 24
	for index := range 30 {
		model.snapshot.Config.Folders = append(model.snapshot.Config.Folders,
			syncthing.Folder{ID: fmt.Sprintf("folder-%02d", index), Label: fmt.Sprintf("Folder %02d", index)})
	}
	model.folderID = "folder-29"
	content := model.View().Content
	if !strings.Contains(content, "Folder 29") {
		t.Fatalf("selected folder is outside narrow view:\n%s", content)
	}
	if !strings.Contains(content, "help") || !strings.Contains(content, "?") {
		t.Fatalf("narrow footer hides help: \n%s", content)
	}
	if lines := strings.Count(content, "\n") + 1; lines > model.height {
		t.Fatalf("narrow view has %d lines", lines)
	}
	model.focus = devicesFocus
	model.snapshot.Config.Devices = nil
	for index := range 30 {
		id := fmt.Sprintf("DEVICE-%02d", index)
		model.snapshot.Config.Devices = append(model.snapshot.Config.Devices,
			syncthing.Device{
				DeviceID:  id,
				Name:      fmt.Sprintf("Device %02d", index),
				Addresses: []string{"dynamic", "tcp://example:22000"},
			})
	}
	model.deviceID = "DEVICE-29"
	model.snapshot.Connections.Connections = map[string]syncthing.Connection{
		"DEVICE-29": {
			Connected: true, Address: "tcp://example:22000",
			Type: "tcp-client", ClientVersion: "v2.1.3",
		},
	}
	model.snapshot.Discovery = map[string]syncthing.DiscoveryEntry{
		"DEVICE-29": {Addresses: []string{"tcp://discovered:22000"}},
	}
	content = model.View().Content
	if !strings.Contains(content, "Device 29") || !strings.Contains(content, "help") ||
		strings.Count(content, "\n")+1 > model.height {
		t.Fatalf("selected device or footer is outside narrow view:\n%s", content)
	}

	model = model.openGlobalMenu()
	model.menu().index = len(model.menu().entries) - 1
	content = model.View().Content
	if !strings.Contains(content, "Shut down Syncthing") {
		t.Fatalf("selected bottom action is outside narrow view:\n%s", content)
	}
}

func TestPopulatedFormAndConfirmationFramesKeepGeometry(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40
	model.task = &editorState{title: "Edit folder", loading: true, requestID: 1}
	model.editor().loading = false
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{"id":"docs","label":"Documents","path":"/data"}`, formContext{})
	model.editor().form = form
	content := model.View().Content
	if plain := ansi.Strip(content); !strings.Contains(plain, "Folder Label") ||
		!strings.Contains(plain, "[h/l] tabs") {
		t.Fatalf("form frame:\n%s", plain)
	}
	assertFrameGeometry(t, content, 120, 40)

	model.task = nil
	model.task = &confirmState{
		title:  "Remove folder Documents?",
		detail: "The Syncthing folder record will be removed. Files remain on disk.",
	}
	content = model.View().Content
	if !strings.Contains(ansi.Strip(content), "Press y to confirm") {
		t.Fatalf("confirmation frame:\n%s", ansi.Strip(content))
	}
	assertFrameGeometry(t, content, 120, 40)
}

func TestConflictAndNotificationWorkspacesUseMasterDetail(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40

	model.activeTab = conflictsTab
	model.conflicts.loaded = true
	model.conflicts.groups = []conflictdomain.Group{{
		ID: "docs:file", FolderID: "docs", FolderName: "Documents",
		Path: "notes/file.txt", Copies: []conflictdomain.File{{
			Name: "file.sync-conflict.txt", Bytes: 42, Available: true,
		}},
	}}
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "Documents"}}
	model.keepConflictSelection()
	conflicts := model.View().Content
	plain := ansi.Strip(conflicts)
	if !strings.Contains(plain, "file.txt  ■ notes") ||
		!strings.Contains(plain, "Missing · 1 copy") ||
		!strings.Contains(plain, "The file itself is gone") {
		t.Fatalf("conflict frame:\n%s", plain)
	}
	assertFrameGeometry(t, conflicts, 120, 40)

	model.activeTab = notificationsTab
	model.snapshot.Config.Options = []byte(
		`{"unackedNotificationIDs":["channelNotification"]}`)
	model.keepNoticeSelection()
	notifications := model.View().Content
	plain = ansi.Strip(notifications)
	if !strings.Contains(plain, "NOTIFICATIONS (1)") ||
		!strings.Contains(plain, "View: [Notifications] (1)") ||
		!strings.Contains(plain, "Automatic upgrades") {
		t.Fatalf("notification frame:\n%s", plain)
	}
	assertFrameGeometry(t, notifications, 120, 40)
}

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
		progressMsg{generation: model.generation, id: 1, device: "LAPTOP", folders: client.snapshot.Completion["LAPTOP"]}, tea.KeyPressMsg{Code: 'l', Text: "l"}, tea.RawMsg{},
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

func BenchmarkOverviewViewManyFolders(b *testing.B) {
	model := clientModel(&fakeClient{})
	model.width = 120
	model.height = 40
	model.snapshot.FolderStatus = make(map[string]syncthing.FolderStatus, 1000)
	for index := range 1000 {
		id := fmt.Sprintf("folder-%04d", index)
		model.snapshot.Config.Folders = append(model.snapshot.Config.Folders,
			syncthing.Folder{ID: id, Label: id})
		model.snapshot.FolderStatus[id] = syncthing.FolderStatus{State: "idle"}
	}
	model.folderID = "folder-0999"
	b.ReportAllocs()
	for b.Loop() {
		_ = model.View()
	}
}

// An empty filter showed only the first letter of its hint.
func TestFiltersShowTheirWholeHint(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{60, 16}, {80, 24}, {120, 40}} {
		start := sendAll(slotModel(), tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		conflicts := start
		conflicts.activeTab, conflicts.conflicts.loaded = conflictsTab, true
		versions, _ := start.openVersions()
		for name, view := range map[string]struct {
			model Model
			hint  string
		}{
			"overview": {start, start.overviewFilter.Placeholder}, "conflicts": {conflicts, conflicts.conflicts.filter.Placeholder},
			"versions": {versions, versions.versions().filter.Placeholder},
		} {
			// The cursor stands on the first letter, so the styles are removed.
			if screen := ansi.Strip(sendAll(view.model, keyPress('/')).View().Content); !strings.Contains(screen, view.hint) {
				t.Errorf("%s at %v does not show %q:\n%s", name, size, view.hint, screen)
			}
		}
	}
}
