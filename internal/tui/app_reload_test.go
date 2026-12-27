// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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
	shows("out of sync (3)")
	if got := model.deviceStatus(laptop); got != loadingStatus {
		t.Fatalf("device shows %v before its state is read", got)
	}
	if folders.rest != nil || model.loading || !model.polling {
		t.Fatal("loading did not end with the last part")
	}
	// How complete a device is can take half a minute: nothing waits for it.
	model = sendAll(model, progressMsg{generation: model.generation, id: model.progressID, device: "LAPTOP",
		folders: client.snapshot.Completion["LAPTOP"]})
	if got := model.deviceStatus(laptop).label; got != "Syncing 40%" {
		t.Fatalf("device shows %q", got)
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
	model = sendAll(model, details, folders)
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

func TestLateHydrationIsIgnored(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.hydrationID = 4
	updated, command := model.updateHydration(hydrationMsg{
		generation: model.generation,
		id:         3,
		snapshot: syncthing.Snapshot{
			System: syncthing.SystemStatus{MyID: "WRONG"},
		},
	})
	if command != nil || updated.snapshot.System.MyID != "" {
		t.Fatal("late hydration changed current state")
	}
}

func TestHydrationEndsRefreshingFeedbackOnly(t *testing.T) {
	t.Parallel()
	for feedback, want := range map[string]string{
		refreshingFeedback:    "",
		"Configuration saved": "Configuration saved",
	} {
		for name, err := range map[string]error{"success": nil, "failure": errors.New("offline")} {
			model := New(context.Background(), &fakeClient{}, Options{})
			model.feedback = footerNote{text: feedback}
			updated, _ := model.updateHydration(hydrationMsg{
				generation: model.generation, id: model.hydrationID, err: err,
			})
			if updated.feedback.text != want {
				t.Errorf("%s with %q left %q", name, feedback, updated.feedback.text)
			}
		}
	}
}

// failedFirstConnection could not reach Syncthing; the command is what follows.
func failedFirstConnection(t *testing.T) (Model, tea.Cmd) {
	t.Helper()
	m := New(context.Background(), &fakeClient{}, Options{})
	m.width, m.height = 100, 30
	return m.updateHydration(hydrationMsg{generation: m.generation, id: m.hydrationID,
		err: errors.New("connection refused")})
}

// Whatever fails, the next try comes by itself, and until then the header does
// say so.
func TestEveryFailureIsRetried(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		refused := errors.New("connection refused")
		online := slotModel()
		online.polling, online.hostCheckStarted = true, true
		for name, fail := range map[string]func() (Model, tea.Cmd){
			"first connection": func() (Model, tea.Cmd) { return failedFirstConnection(t) },
			"reload": func() (Model, tea.Cmd) {
				m, _ := online.startHydration()
				return m.updateHydration(hydrationMsg{generation: m.generation, id: m.hydrationID, err: refused})
			},
			"events": func() (Model, tea.Cmd) {
				return online.updateEvents(eventsMsg{generation: online.generation, err: refused})
			},
		} {
			m, command := fail()
			if header := ansi.Strip(m.headerView(100)); !strings.Contains(header, "NOT CONNECTED") {
				t.Errorf("%s: the header says %q", name, header)
			}
			if command == nil {
				t.Errorf("%s: nothing brings the next try", name)
			} else if delay := reloadComes(m, command); delay > retryInterval {
				t.Errorf("%s: the next try comes after %v, want %v", name, delay, retryInterval)
			}
		}
	})
}

// The retry must not flip the screen to "Loading" and back.
func TestRetryKeepsTheFailureScreen(t *testing.T) {
	t.Parallel()
	m, _ := failedFirstConnection(t)
	m, _ = m.startHydration() // the scheduled retry runs
	view := ansi.Strip(m.View().Content)
	if !m.loading || !strings.Contains(view, "Connection failed") ||
		!strings.Contains(view, retryingText) || strings.Contains(view, "Loading folders") {
		t.Fatalf("screen during a retry:\n%s", view)
	}
}

func TestRRetriesAtOnce(t *testing.T) {
	t.Parallel()
	m, _ := failedFirstConnection(t)
	id := m.hydrationID
	m = sendAll(m, keyPress('r'))
	if !m.loading || m.hydrationID == id {
		t.Fatal("r did not retry at once")
	}
}

func TestRetryThatConnectsLeavesTheFailureScreen(t *testing.T) {
	t.Parallel()
	m, _ := failedFirstConnection(t)
	m, _ = m.startHydration()
	m = sendAll(m, hydrationMsg{generation: m.generation, id: m.hydrationID})
	view := ansi.Strip(m.View().Content)
	if m.linkErr != nil || strings.Contains(view, "Connection failed") {
		t.Fatalf("after connecting:\n%s", view)
	}
}

func TestRestartRequiresNewDaemonStartEvidence(t *testing.T) {
	t.Parallel()
	started := time.Now().Add(-time.Hour).Round(time.Second)
	model := clientModel(&fakeClient{})
	model.operation = "confirm restart"
	model.snapshot.System.StartTime = started
	updated, command := model.updateOperation(operationMsg{
		generation: model.generation, name: "confirm restart", success: "requested",
		kind: actionRestart,
	})
	model = updated
	if command == nil || model.restart == nil || model.operation == "" {
		t.Fatalf("restart state = %#v", model)
	}
	updated, _ = model.updateHydration(hydrationMsg{
		generation: model.generation,
		id:         model.hydrationID,
		snapshot: syncthing.Snapshot{
			System: syncthing.SystemStatus{StartTime: started.Add(time.Minute)},
		},
	})
	model = updated
	if model.restart != nil || model.operation != "" ||
		!strings.Contains(model.feedback.text, "completed") {
		t.Fatalf("restart completion state = %#v", model)
	}
}

func TestRestartWaitExpiresWhenDaemonNeverReturns(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.updatedAt = time.Now()
	model.restart = &restartWait{deadline: time.Now().Add(time.Minute)}
	model.operation = "waiting for Syncthing restart"
	failure := hydrationMsg{
		generation: model.generation, id: model.hydrationID, err: errors.New("connection refused"),
	}

	waiting, _ := model.updateHydration(failure)
	if waiting.restart == nil || waiting.operation == "" {
		t.Fatalf("wait ended before its deadline: %#v", waiting)
	}

	waiting.restart.deadline = time.Now().Add(-time.Second)
	expired, command := waiting.updateHydration(failure)
	if expired.restart != nil || expired.operation != "" {
		t.Fatalf("wait survived its deadline: %#v", expired)
	}
	if expired.err == nil || !strings.Contains(expired.err.Error(), "restart was requested") {
		t.Fatalf("err = %v", expired.err)
	}
	if command == nil {
		t.Fatal("reconciliation stopped after the wait expired")
	}
}
