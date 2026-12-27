// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type progressClient struct {
	*fakeClient
	asked []string
	err   error
}

func (p *progressClient) DeviceProgress(_ context.Context, device string, folders []string) (map[string]syncthing.Completion, error) {
	progress := map[string]syncthing.Completion{}
	for _, folder := range folders {
		p.asked = append(p.asked, device+" "+folder)
		if folder != "paused" {
			progress[folder] = syncthing.Completion{GlobalBytes: 10}
		}
	}
	return progress, p.err
}

// The progress of all devices was read again every 30 seconds. With a million
// files that took longer than 30 seconds, and Syncthing did nothing else.
func TestProgressIsReadOnce(t *testing.T) {
	t.Parallel()
	client := &progressClient{fakeClient: &fakeClient{}}
	m := New(context.Background(), client, Options{})
	folder := func(id string, devices ...string) syncthing.Folder {
		one := syncthing.Folder{ID: id, Devices: []syncthing.FolderDevice{{DeviceID: "ME"}}}
		for _, device := range devices {
			one.Devices = append(one.Devices, syncthing.FolderDevice{DeviceID: device})
		}
		return one
	}
	snapshot := func(folders ...syncthing.Folder) syncthing.Snapshot {
		return syncthing.Snapshot{System: syncthing.SystemStatus{MyID: "ME"}, Config: syncthing.Config{Folders: folders},
			Connections: syncthing.Connections{Connections: map[string]syncthing.Connection{"B": {Connected: true}}}}
	}
	// reload ends a full reload and all that it starts for the progress.
	reload := func(next syncthing.Snapshot) []string {
		client.asked = nil
		m.takeSnapshot(next)
		updated, command := m.readProgress()
		for command != nil {
			updated, command = updated.updateProgress(command().(progressMsg))
		}
		m = updated
		return client.asked
	}
	two := snapshot(folder("docs", "A", "B"), folder("paused", "B"))
	expect := func(step string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: asked for %q, want %q", step, got, want)
		}
	}
	expect("start, the connected device first", reload(two), "B docs", "B paused", "A docs")
	expect("the next reload", reload(two))
	if m.progressStop != nil || !m.progressKnown("A") || !m.progressKnown("B") {
		t.Error("the read did not end")
	}
	expect("a new folder", reload(snapshot(two.Config.Folders[0], two.Config.Folders[1], folder("new", "A"))), "A new")
	reload(snapshot(folder("new", "A")))
	if len(m.snapshot.Completion["B"]) != 0 || len(m.snapshot.Completion["A"]) != 1 {
		t.Errorf("folders that are not shared any more still count: %v", m.snapshot.Completion)
	}
	m.progressDue = true // r, a gap or a lost connection
	expect("everything again", reload(two), "B docs", "B paused", "A docs")

	client.err = errors.New("refused")
	m.progressDue = true
	reload(two)
	if m.progressStop != nil {
		t.Error("an error stops the read for good")
	}
}

// Until the first answer nobody knows, and an older read must not come late.
func TestProgressOfAnOlderReadIsDropped(t *testing.T) {
	t.Parallel()
	m, _ := hydratingModel(t)
	m.takeSnapshot(m.client.(*fakeClient).snapshot)
	m, first := m.readProgress()
	if m.progressKnown("LAPTOP") {
		t.Error("the device is known before it was read")
	}
	late := first().(progressMsg)
	m.progressDue = true
	m, second := m.readProgress()
	if m, _ = m.updateProgress(late); m.progressKnown("LAPTOP") || !m.unchanged {
		t.Error("the older read was taken")
	}
	if m, _ = m.updateProgress(second().(progressMsg)); !m.progressKnown("LAPTOP") {
		t.Error("the newer read was not taken")
	}
}
