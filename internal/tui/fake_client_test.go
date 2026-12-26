// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// fakeClient is a daemon that answers from its fields and records what is
// written. The embedded nil Client makes every other call fail loudly instead
// of quietly succeeding.
type fakeClient struct {
	Client
	snapshot       syncthing.Snapshot
	detailsErr     error
	configDocument json.RawMessage
	resource       json.RawMessage // a folder or device outside configDocument
	defaults       json.RawMessage // of a new folder or device
	defaultIgnores json.RawMessage
	ignores        []string // of every folder
	versions       syncthing.Versions
	ignored        syncthing.IgnoredEntries
	failures       syncthing.RestoreFailures // of a restore of versions

	writes []string // "what where with what", in order
	refuse string   // the first write that starts like this fails

	mu           sync.Mutex
	events       []syncthing.Event
	eventTypes   []string
	blockEvents  bool
	eventActive  int
	eventMaximum int
	eventStarted chan struct{}
}

func (f *fakeClient) write(what string, body any) error {
	if body != nil {
		text, _ := json.Marshal(body)
		what += " " + string(text)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != "" && strings.HasPrefix(what, f.refuse) {
		f.refuse = ""
		return errors.New("HTTP 500")
	}
	f.writes = append(f.writes, what)
	return nil
}

// apply keeps what was written, so that a later read answers like the real one:
// change gets the item of configDocument with that ID, or the section.
func (f *fakeClient) apply(section, id string, change func(map[string]any)) {
	var config map[string]any
	if json.Unmarshal(f.configDocument, &config) != nil {
		return
	}
	if id == "" {
		fields, _ := config[section].(map[string]any)
		change(fields)
	}
	for _, item := range anySlice(config[section]) {
		if fields, _ := item.(map[string]any); fields["id"] == id || fields["deviceID"] == id {
			change(fields)
		}
	}
	f.configDocument, _ = json.Marshal(config)
}

func patched(fields map[string]json.RawMessage) func(map[string]any) {
	return func(item map[string]any) {
		for key, raw := range fields {
			var value any
			_ = json.Unmarshal(raw, &value)
			item[key] = value
		}
	}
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

func (f *fakeClient) Events(ctx context.Context, _ int64, _, _ int, types []string) ([]syncthing.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.eventTypes = types
	if !f.blockEvents {
		return f.events, nil
	}
	f.eventActive++
	f.eventMaximum = max(f.eventMaximum, f.eventActive)
	f.mu.Unlock()
	f.eventStarted <- struct{}{}
	<-ctx.Done()
	f.mu.Lock()
	f.eventActive--
	return nil, ctx.Err()
}

func (f *fakeClient) ConfigDocument(context.Context) (json.RawMessage, error) {
	if len(f.configDocument) == 0 {
		return json.RawMessage(`{"folders":[],"devices":[],"options":{},"gui":{}}`), nil
	}
	return f.configDocument, nil
}

func (f *fakeClient) Resource(_ context.Context, _ syncthing.ResourceKind, id string) (json.RawMessage, error) {
	var config struct{ Folders, Devices []json.RawMessage }
	_ = json.Unmarshal(f.configDocument, &config)
	for _, item := range append(append(config.Folders, config.Devices...), f.resource) {
		var identity struct{ ID, DeviceID string }
		if json.Unmarshal(item, &identity) == nil && cmp.Or(identity.ID, identity.DeviceID) == id {
			return item, nil
		}
	}
	return nil, &syncthing.Error{Status: http.StatusNotFound}
}

func (f *fakeClient) DefaultResource(context.Context, syncthing.ResourceKind) (json.RawMessage, error) {
	if f.defaults == nil {
		return json.RawMessage(`{}`), nil
	}
	return f.defaults, nil
}

func (f *fakeClient) Section(context.Context, syncthing.ConfigSection) (json.RawMessage, error) {
	if f.defaultIgnores == nil {
		return json.RawMessage(`{}`), nil
	}
	return f.defaultIgnores, nil
}

// ValidateDeviceID takes any spelling, like Syncthing, and answers an empty ID
// for one that is wrong.
func (f *fakeClient) ValidateDeviceID(_ context.Context, id string) (string, error) {
	if id == "nonsense" {
		return "", nil
	}
	return strings.ToUpper(strings.ReplaceAll(id, " ", "")), nil
}

func (f *fakeClient) RandomString(context.Context, int) (string, error) { return "generated", nil }

func (f *fakeClient) IgnorePatterns(context.Context, string) (syncthing.IgnorePatterns, error) {
	return syncthing.IgnorePatterns{Ignore: f.ignores}, nil
}

func (f *fakeClient) Themes(context.Context) ([]string, error) { return nil, nil }

func (f *fakeClient) IgnoredEntries(context.Context) (syncthing.IgnoredEntries, error) {
	return f.ignored, nil
}

// UnignoreDevice stops with the request, like the real client.
func (f *fakeClient) UnignoreDevice(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return f.write("unignore device/"+id, nil)
}

func (f *fakeClient) Versions(context.Context, string) (syncthing.Versions, error) {
	return f.versions, nil
}

func (f *fakeClient) SetFolderPaused(_ context.Context, id string, paused bool) error {
	return f.write("pause folder/"+id, paused)
}

func (f *fakeClient) SetDevicePaused(_ context.Context, id string, paused bool) error {
	return f.write("pause device/"+id, paused)
}

func (f *fakeClient) Scan(_ context.Context, id, _ string) error { return f.write("scan "+id, nil) }

func (f *fakeClient) Override(_ context.Context, id string) error {
	return f.write("override "+id, nil)
}

func (f *fakeClient) Revert(_ context.Context, id string) error { return f.write("revert "+id, nil) }

func (f *fakeClient) Restart(context.Context) error { return f.write("restart", nil) }

func (f *fakeClient) Shutdown(context.Context) error { return f.write("shutdown", nil) }

func (f *fakeClient) AddResource(_ context.Context, kind syncthing.ResourceKind, document json.RawMessage) error {
	return f.write("add "+string(kind), document)
}

func (f *fakeClient) ReplaceResource(_ context.Context, kind syncthing.ResourceKind, id string, document json.RawMessage) error {
	if err := f.write("replace "+string(kind)+"/"+id, document); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(document, &fields)
	f.apply(string(kind)+"s", id, func(item map[string]any) {
		clear(item)
		patched(fields)(item)
	})
	return nil
}

func (f *fakeClient) ReplaceSection(_ context.Context, section syncthing.ConfigSection, document json.RawMessage) error {
	return f.write("replace "+string(section), document)
}

func (f *fakeClient) DeleteResource(_ context.Context, kind syncthing.ResourceKind, id string) error {
	return f.write("delete "+string(kind)+"/"+id, nil)
}

func (f *fakeClient) PatchConfig(_ context.Context, fields map[string]json.RawMessage) error {
	return f.write("patch config", fields)
}

func (f *fakeClient) PatchSection(_ context.Context, section syncthing.ConfigSection, fields map[string]json.RawMessage) error {
	if err := f.write("patch "+string(section), fields); err != nil {
		return err
	}
	f.apply(string(section), "", patched(fields))
	return nil
}

func (f *fakeClient) PatchResource(_ context.Context, kind syncthing.ResourceKind, id string, fields map[string]json.RawMessage) error {
	if err := f.write("patch "+string(kind)+"/"+id, fields); err != nil {
		return err
	}
	f.apply(string(kind)+"s", id, patched(fields))
	return nil
}

func (f *fakeClient) ReplaceIgnorePatterns(_ context.Context, id string, patterns []string) error {
	return f.write("ignores "+id, patterns)
}

func (f *fakeClient) RestoreVersions(_ context.Context, id string, _ syncthing.RestoreSelection) (syncthing.RestoreFailures, error) {
	return f.failures, f.write("restore "+id, nil)
}

// clientModel is connected to client; nothing is loaded.
func clientModel(client *fakeClient) Model {
	m := New(context.Background(), client, Options{})
	m.loading, m.link = false, linkOnline
	return m
}

// coloredModel draws with colors. Without them all roles look the same, and a
// test that compares two of them cannot fail.
func coloredModel() Model {
	m, _ := clientModel(&fakeClient{}).update(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	return m
}

// slotModel is online with one folder and a pending "Restart needed" notice.
func slotModel() Model {
	m := clientModel(&fakeClient{})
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

func keyPress(character rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: character, Text: string(character)}
}
