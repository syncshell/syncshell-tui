// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func hydratingModel(t *testing.T) (Model, *fakeClient) {
	t.Helper()
	shared := []syncthing.FolderDevice{{DeviceID: "LOCAL"}, {DeviceID: "LAPTOP"}}
	client := &fakeClient{snapshot: syncthing.Snapshot{
		System: syncthing.SystemStatus{MyID: "LOCAL"},
		Config: syncthing.Config{
			Folders: []syncthing.Folder{{ID: "photos", Label: "Photos", Devices: shared}},
			Devices: []syncthing.Device{{DeviceID: "LOCAL", Name: "here"}, {DeviceID: "LAPTOP", Name: "laptop"}},
		},
		Connections: syncthing.Connections{Connections: map[string]syncthing.Connection{"LAPTOP": {Connected: true}}},
		FolderStatus: map[string]syncthing.FolderStatus{
			"photos": {State: "idle", NeedTotalItems: 3, GlobalFiles: 9},
		},
		Completion: map[string]map[string]syncthing.Completion{
			"LAPTOP": {"photos": {GlobalBytes: 100, NeedBytes: 60, NeedItems: 2}},
		},
	}}
	model := New(context.Background(), client, Options{})
	return sendAll(model, tea.WindowSizeMsg{Width: 120, Height: 35}), client
}

// The names show at once, and no part claims a healthy state before it is known.
func TestNamesShowBeforeTheStates(t *testing.T) {
	t.Parallel()
	model, client := hydratingModel(t)
	laptop := client.snapshot.Config.Devices[1]
	step := func(command tea.Cmd) (hydrationMsg, tea.Cmd) {
		message := command().(hydrationMsg)
		next, following := model.Update(message)
		model = next.(Model)
		return message, following
	}
	shows := func(want string, never ...string) {
		t.Helper()
		screen := strings.ToLower(ansi.Strip(model.View().Content))
		if !strings.Contains(screen, "photos") || !strings.Contains(screen, want) {
			t.Fatalf("no %q on screen:\n%s", want, screen)
		}
		for _, text := range never {
			if strings.Contains(screen, text) {
				t.Fatalf("%q before it is known:\n%s", text, screen)
			}
		}
	}

	base, _ := step(firstHydrationCmd(model.ctx, client, model.generation, model.hydrationID))
	shows("loading", "up to date", "0 files", "unknown")
	if got := model.deviceStatus(laptop); got != loadingStatus {
		t.Fatalf("device shows %v before its state is read", got)
	}
	if got := model.programStatus(); got.state != "working" {
		t.Fatalf("terminal tab shows %v while loading", got)
	}
	if model.polling || !model.loading {
		t.Fatal("events must wait until every part is there")
	}

	details, _ := step(base.rest)
	shows("loading", "up to date", "0 files", "unknown")
	if got := model.deviceStatus(laptop); got != loadingStatus {
		t.Fatalf("device shows %v before its state is read", got)
	}

	folders, _ := step(details.rest)
	shows("out of sync (3)", "loading")
	if got := model.deviceStatus(laptop); got != loadingStatus {
		t.Fatalf("device shows %v before its state is read", got)
	}

	devices, _ := step(folders.rest)
	if got := model.deviceStatus(laptop).label; got != "Syncing 40%" {
		t.Fatalf("device shows %q", got)
	}
	if devices.rest != nil || model.loading || !model.polling {
		t.Fatal("loading did not end with the last part")
	}
}

// A change made while the states still load must not be lost to older answers.
func TestReloadWaitsForTheLastPart(t *testing.T) {
	t.Parallel()
	model, client := hydratingModel(t)
	base := firstHydrationCmd(model.ctx, client, model.generation, model.hydrationID)().(hydrationMsg)
	model = sendAll(model, base)
	model, _ = model.startHydration()
	if !model.dirty {
		t.Fatal("the reload was dropped")
	}
	details := base.rest().(hydrationMsg)
	folders := details.rest().(hydrationMsg)
	before := model.hydrationID
	model = sendAll(model, details, folders, folders.rest())
	if model.dirty || !model.loading || model.hydrationID == before {
		t.Fatal("no reload after the last part")
	}
}

// Syncthing may go away after the names: they stay, marked as stale, and the
// next try reads everything again.
func TestStartInterruptedAfterTheNames(t *testing.T) {
	t.Parallel()
	model, client := hydratingModel(t)
	client.detailsErr = errors.New("gone")
	base := firstHydrationCmd(model.ctx, client, model.generation, model.hydrationID)().(hydrationMsg)
	model = sendAll(model, base, base.rest())
	if model.link != linkDown || model.loading || model.programStatus().state != "error" {
		t.Fatalf("link %v, loading %v, tab %v", model.link, model.loading, model.programStatus())
	}
	screen := strings.ToLower(ansi.Strip(model.View().Content))
	if !strings.Contains(screen, "photos") || strings.Contains(screen, "up to date") {
		t.Fatalf("screen after the interruption:\n%s", screen)
	}
}
