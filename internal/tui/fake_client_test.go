// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// fakeClient implements the calls these tests exercise. The embedded nil Client
// makes any other daemon call fail loudly instead of quietly succeeding.
type fakeClient struct {
	Client
	mu             sync.Mutex
	snapshot       syncthing.Snapshot
	pausedFolders  []string
	pausedDevices  []string
	scans          []string
	resource       json.RawMessage
	configDocument json.RawMessage
	patches        []string // "scope body" for each PATCH
	folderWrites   map[string]json.RawMessage
	replacements   int
	blockEvents    bool
	eventActive    int
	eventMaximum   int
	eventStarted   chan struct{}
	events         []syncthing.Event
	eventTypes     []string
	eventErr       error
	detailsErr     error
}

func (f *fakeClient) Endpoint() string { return "http://127.0.0.1:8384" }

func (f *fakeClient) ConfigPath() string { return "" }

func (f *fakeClient) Local() bool { return true }

func (f *fakeClient) Hydrate(context.Context, []string) (syncthing.Snapshot, error) {
	return f.snapshot, nil
}

func (f *fakeClient) HydrateBase(context.Context, []string) (syncthing.Snapshot, error) {
	return syncthing.Snapshot{Config: f.snapshot.Config, System: f.snapshot.System}, nil
}

func (f *fakeClient) HydrateDetails(_ context.Context, snapshot *syncthing.Snapshot) error {
	if f.detailsErr != nil {
		return f.detailsErr
	}
	folders, devices := snapshot.FolderStatus, snapshot.Completion
	*snapshot = f.snapshot
	snapshot.FolderStatus, snapshot.Completion = folders, devices
	return nil
}

func (f *fakeClient) HydrateFolders(_ context.Context, snapshot *syncthing.Snapshot) {
	snapshot.FolderStatus = f.snapshot.FolderStatus
}

func (f *fakeClient) HydrateDevices(_ context.Context, snapshot *syncthing.Snapshot) {
	snapshot.Completion = f.snapshot.Completion
}

func (f *fakeClient) Events(
	ctx context.Context,
	_ int64,
	_ int,
	_ int,
	types []string,
) ([]syncthing.Event, error) {
	f.mu.Lock()
	f.eventTypes = types
	f.mu.Unlock()
	if f.blockEvents {
		f.mu.Lock()
		f.eventActive++
		f.eventMaximum = max(f.eventMaximum, f.eventActive)
		f.mu.Unlock()
		if f.eventStarted != nil {
			f.eventStarted <- struct{}{}
		}
		<-ctx.Done()
		f.mu.Lock()
		f.eventActive--
		f.mu.Unlock()
		return nil, ctx.Err()
	}
	return f.events, f.eventErr
}

func (f *fakeClient) SetFolderPaused(_ context.Context, id string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pausedFolders = append(f.pausedFolders, id)
	return nil
}

func (f *fakeClient) SetDevicePaused(_ context.Context, id string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pausedDevices = append(f.pausedDevices, id)
	return nil
}

func (f *fakeClient) Scan(_ context.Context, id, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scans = append(f.scans, id)
	return nil
}

func (f *fakeClient) ConfigDocument(context.Context) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.configDocument) == 0 {
		return json.RawMessage(`{"folders":[],"devices":[],"options":{},"gui":{}}`), nil
	}
	return append(json.RawMessage(nil), f.configDocument...), nil
}

func (f *fakeClient) record(scope string, fields map[string]json.RawMessage) error {
	body, _ := json.Marshal(fields)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.patches = append(f.patches, scope+" "+string(body))
	return nil
}

func (f *fakeClient) PatchConfig(_ context.Context, fields map[string]json.RawMessage) error {
	return f.record("config", fields)
}

func (f *fakeClient) PatchSection(
	_ context.Context,
	section syncthing.ConfigSection,
	fields map[string]json.RawMessage,
) error {
	return f.record(string(section), fields)
}

func (f *fakeClient) PatchResource(
	_ context.Context,
	kind syncthing.ResourceKind,
	id string,
	fields map[string]json.RawMessage,
) error {
	return f.record(string(kind)+"/"+id, fields)
}

func (f *fakeClient) Resource(
	_ context.Context,
	kind syncthing.ResourceKind,
	id string,
) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if kind == syncthing.ResourceFolder && len(f.configDocument) > 0 {
		var config struct {
			Folders []json.RawMessage `json:"folders"`
		}
		_ = json.Unmarshal(f.configDocument, &config)
		for _, folder := range config.Folders {
			var identity struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(folder, &identity) == nil && identity.ID == id {
				return folder, nil
			}
		}
	}
	if len(f.resource) == 0 {
		return nil, &syncthing.Error{Status: http.StatusNotFound}
	}
	return append(json.RawMessage(nil), f.resource...), nil
}

func (f *fakeClient) DefaultResource(context.Context, syncthing.ResourceKind) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

func (f *fakeClient) ReplaceResource(
	_ context.Context,
	kind syncthing.ResourceKind,
	id string,
	document json.RawMessage,
) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replacements++
	if kind == syncthing.ResourceFolder {
		if f.folderWrites == nil {
			f.folderWrites = make(map[string]json.RawMessage)
		}
		f.folderWrites[id] = append(json.RawMessage(nil), document...)
	}
	return nil
}

func (f *fakeClient) Section(context.Context, syncthing.ConfigSection) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

func (f *fakeClient) ValidateDeviceID(_ context.Context, id string) (string, error) {
	return id, nil
}

func (f *fakeClient) RandomString(context.Context, int) (string, error) {
	return "generated", nil
}

func (f *fakeClient) IgnorePatterns(context.Context, string) (syncthing.IgnorePatterns, error) {
	return syncthing.IgnorePatterns{}, nil
}

func (f *fakeClient) Themes(context.Context) ([]string, error) { return nil, nil }

func keyPress(character rune) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: character, Text: string(character)})
}

// slotModel is online with one folder and a pending "Restart needed" notice.
func slotModel() Model {
	m := New(context.Background(), &fakeClient{}, Options{})
	m.loading = false
	m.link = linkOnline
	m.updatedAt = time.Now()
	m.width, m.height = 120, 36
	m.snapshot.System.MyID = "LOCAL"
	m.snapshot.System.StartTime = time.Now().Add(-time.Hour).Round(time.Second)
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "docs"}}
	m.folderID = "docs"
	m.snapshot.RestartRequired = true
	return m
}

func sendAll(m Model, messages ...tea.Msg) Model {
	for _, message := range messages {
		next, _ := m.Update(message)
		m = next.(Model)
	}
	return m
}

func assertFrameGeometry(t *testing.T, content string, width, height int) {
	t.Helper()
	lines := strings.Split(content, "\n")
	if len(lines) != height {
		t.Fatalf("frame height = %d, want %d", len(lines), height)
	}
	for index, line := range lines {
		if got := ansi.StringWidth(line); got != width {
			t.Fatalf("line %d width = %d, want %d", index, got, width)
		}
	}
}
