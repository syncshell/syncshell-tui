// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

type fakeClient struct {
	mu             sync.Mutex
	snapshot       syncthing.Snapshot
	pausedFolders  []string
	pausedDevices  []string
	scans          []string
	resource       json.RawMessage
	configDocument json.RawMessage
	replacedConfig json.RawMessage
	replacements   int
	blockEvents    bool
	eventActive    int
	eventMaximum   int
	eventStarted   chan struct{}
	events         []syncthing.Event
	eventErr       error
}

func (f *fakeClient) Endpoint() string   { return "http://127.0.0.1:8384" }
func (f *fakeClient) ConfigPath() string { return "" }
func (f *fakeClient) Local() bool        { return true }
func (f *fakeClient) SystemPaths(context.Context) (syncthing.SystemPaths, error) {
	return syncthing.SystemPaths{}, nil
}

func (f *fakeClient) Hydrate(context.Context) (syncthing.Snapshot, error) {
	return f.snapshot, nil
}

func (f *fakeClient) Events(
	ctx context.Context,
	_ int64,
	_ int,
	_ int,
	_ []string,
) ([]syncthing.Event, error) {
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

func (f *fakeClient) Browse(context.Context, string, string) ([]syncthing.BrowseEntry, error) {
	return nil, nil
}

func (f *fakeClient) FileInfo(context.Context, string, string) (syncthing.FileInfo, error) {
	return syncthing.FileInfo{}, nil
}

func (f *fakeClient) ConfigDocument(context.Context) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.configDocument) == 0 {
		return json.RawMessage(`{"folders":[],"devices":[],"options":{},"gui":{}}`), nil
	}
	return append(json.RawMessage(nil), f.configDocument...), nil
}

func (f *fakeClient) ReplaceConfigDocument(_ context.Context, document json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replacedConfig = append(json.RawMessage(nil), document...)
	return nil
}

func (f *fakeClient) Resource(context.Context, syncthing.ResourceKind, string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append(json.RawMessage(nil), f.resource...), nil
}

func (f *fakeClient) DefaultResource(context.Context, syncthing.ResourceKind) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

func (f *fakeClient) AddResource(context.Context, syncthing.ResourceKind, json.RawMessage) error {
	return nil
}

func (f *fakeClient) ReplaceResource(context.Context, syncthing.ResourceKind, string, json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replacements++
	return nil
}

func (f *fakeClient) DeleteResource(context.Context, syncthing.ResourceKind, string) error {
	return nil
}

func (f *fakeClient) Section(context.Context, syncthing.ConfigSection) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

func (f *fakeClient) ReplaceSection(context.Context, syncthing.ConfigSection, json.RawMessage) error {
	return nil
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
func (f *fakeClient) ReplaceIgnorePatterns(context.Context, string, []string) error {
	return nil
}
func (f *fakeClient) Themes(context.Context) ([]string, error) { return nil, nil }

func (f *fakeClient) Override(context.Context, string) error { return nil }
func (f *fakeClient) Revert(context.Context, string) error   { return nil }
func (f *fakeClient) SystemAction(context.Context, string) error {
	return nil
}
func (f *fakeClient) DismissPending(context.Context, string, string) error { return nil }
func (f *fakeClient) IgnorePending(context.Context, string, string, string, string, string) error {
	return nil
}
func (f *fakeClient) AcknowledgeNotification(context.Context, string) error { return nil }
func (f *fakeClient) ClearErrors(context.Context) error                     { return nil }
func (f *fakeClient) ShareFolder(context.Context, string, string) error     { return nil }
func (f *fakeClient) RecentChanges(context.Context, int) ([]syncthing.Event, error) {
	return nil, nil
}
func (f *fakeClient) Logs(context.Context, time.Time) (syncthing.LogResponse, error) {
	return syncthing.LogResponse{}, nil
}
func (f *fakeClient) LogFacilities(context.Context) (syncthing.LogFacilities, error) {
	return syncthing.LogFacilities{}, nil
}
func (f *fakeClient) ReplaceLogLevels(context.Context, map[string]string) error { return nil }
func (f *fakeClient) UsageReport(context.Context, int) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}
func (f *fakeClient) SaveSupportBundle(context.Context, string) error { return nil }
func (f *fakeClient) SetUsageReporting(context.Context, int, bool) error {
	return nil
}
func (f *fakeClient) SetResourcesPaused(
	context.Context,
	syncthing.ResourceKind,
	[]string,
	bool,
) syncthing.BulkFailures {
	return nil
}
func (f *fakeClient) SetNotificationOption(context.Context, string, string, bool) error {
	return nil
}
func (f *fakeClient) EnableWatchers(context.Context, []syncthing.Folder) syncthing.BulkFailures {
	return nil
}
func (f *fakeClient) IgnoredEntries(context.Context) (syncthing.IgnoredEntries, error) {
	return syncthing.IgnoredEntries{}, nil
}
func (f *fakeClient) UnignoreDevice(context.Context, string) error         { return nil }
func (f *fakeClient) UnignoreFolder(context.Context, string, string) error { return nil }

func (f *fakeClient) FolderItems(
	context.Context,
	syncthing.ItemKind,
	string,
	string,
	int,
	int,
) (syncthing.ItemPage, error) {
	return syncthing.ItemPage{}, nil
}

func (f *fakeClient) Prioritize(
	context.Context,
	string,
	string,
	int,
	int,
) (syncthing.ItemPage, error) {
	return syncthing.ItemPage{}, nil
}
func (f *fakeClient) Versions(context.Context, string) (syncthing.Versions, error) {
	return syncthing.Versions{}, nil
}
func (f *fakeClient) RestoreVersions(
	context.Context,
	string,
	syncthing.RestoreSelection,
) (syncthing.RestoreFailures, error) {
	return syncthing.RestoreFailures{}, nil
}

func TestSelectionSurvivesReorderedRefresh(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.folderID = "beta"
	model.deviceID = "REMOTE"
	model.snapshot = syncthing.Snapshot{
		Config: syncthing.Config{
			Folders: []syncthing.Folder{{ID: "beta"}, {ID: "alpha"}},
			Devices: []syncthing.Device{{DeviceID: "REMOTE"}, {DeviceID: "LOCAL"}},
		},
		System: syncthing.SystemStatus{MyID: "LOCAL"},
	}

	updated, _ := model.updateHydration(hydrationMsg{
		generation: model.generation,
		id:         model.hydrationID,
		snapshot:   model.snapshot,
	})
	if updatedModel := updated.(Model); updatedModel.folderID != "beta" ||
		updatedModel.deviceID != "REMOTE" {
		t.Fatalf("selection = %q, %q", updatedModel.folderID, updatedModel.deviceID)
	}
}

func TestPauseCommandCapturesSelectedIdentity(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.online = true
	model.loading = false
	model.folderID = "alpha"
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "alpha"}, {ID: "beta"}}

	updated, command := model.updateKey(keyPress('p'))
	model = updated.(Model)
	model.folderID = "beta"
	message := command().(operationMsg)
	if message.err != nil {
		t.Fatal(message.err)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.pausedFolders) != 1 || client.pausedFolders[0] != "alpha" {
		t.Fatalf("paused folders = %#v", client.pausedFolders)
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
	if command != nil || updated.(Model).snapshot.System.MyID != "" {
		t.Fatal("late hydration changed current state")
	}
}

func TestEventCommandDetectsCursorGap(t *testing.T) {
	t.Parallel()
	client := &fakeClient{events: []syncthing.Event{{ID: 1012}, {ID: 1013}}}
	message := pollEventsCmd(context.Background(), client, 1, 10)().(eventsMsg)
	if !message.gap || message.cursor != 1013 {
		t.Fatalf("event result = %#v", message)
	}
	client.events = []syncthing.Event{{ID: 13}}
	message = pollEventsCmd(context.Background(), client, 1, 10)().(eventsMsg)
	if message.gap {
		t.Fatal("ordinary filtered event IDs were treated as a buffer gap")
	}
}

func TestInterruptQuitsWhileMenuIsOpen(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.surface = surfaceMenu
	model.menu = &actionMenu{title: "Actions", entries: []actionEntry{{"One", "one"}}}
	updated, command := model.updateKey(tea.KeyPressMsg(tea.Key{
		Code: 'c', Mod: tea.ModCtrl,
	}))
	if command == nil {
		t.Fatal("interrupt did not return a quit command")
	}
	if _, ok := command().(tea.QuitMsg); !ok {
		t.Fatal("interrupt command did not quit")
	}
	if updated.(Model).ctx.Err() == nil {
		t.Fatal("interrupt did not cancel network context")
	}
}

func TestShellExposesTabsAndSanitizesDaemonText(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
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

func keyPress(character rune) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: character, Text: string(character)})
}

func TestEditorMasksAndRestoresSecrets(t *testing.T) {
	t.Parallel()
	baseline := json.RawMessage(`{"user":"me","password":"secret","nested":{"apiKey":"key"}}`)
	display, err := transformSecrets(baseline, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(display), "secret") || strings.Contains(string(display), `"key"`) ||
		strings.Count(string(display), secretPlaceholder) != 2 {
		t.Fatalf("masked display = %s", display)
	}
	restored, err := restoreSecrets(display, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(restored, baseline) {
		t.Fatalf("restored = %s", restored)
	}
}

func TestConnectionFieldsChanged(t *testing.T) {
	t.Parallel()
	baseline := json.RawMessage(`{"address":"127.0.0.1:8384","apiKey":"secret","theme":"default"}`)
	if connectionFieldsChanged(baseline,
		json.RawMessage(`{"address":"127.0.0.1:8384","apiKey":"secret","theme":"dark"}`)) {
		t.Fatal("theme-only change requires reconnect")
	}
	if !connectionFieldsChanged(baseline,
		json.RawMessage(`{"address":"127.0.0.1:9384","apiKey":"secret","theme":"default"}`)) {
		t.Fatal("address change did not require reconnect")
	}
}

func TestEditorRefusesConcurrentExternalChange(t *testing.T) {
	t.Parallel()
	client := &fakeClient{resource: json.RawMessage(`{"id":"alpha","label":"Original","path":"/data"}`)}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model, load := model.openResourceEditor(syncthing.ResourceFolder, "alpha", false)
	loaded := load().(editorLoadedMsg)
	model, _ = model.updateEditorLoaded(loaded)
	setFormField(t, model.editor.form, "label", "Mine")
	client.mu.Lock()
	client.resource = json.RawMessage(`{"id":"alpha","label":"External","path":"/data"}`)
	client.mu.Unlock()
	model, save := model.saveEditor()
	saved := save().(editorSavedMsg)
	if !saved.stale || saved.err != nil {
		t.Fatalf("save result = %#v", saved)
	}
	model, _ = model.updateEditorSaved(saved)
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.replacements != 0 || model.editor.err == nil {
		t.Fatal("stale draft replaced external configuration")
	}
}

func TestNarrowViewsKeepSelectionVisible(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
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

	model.snapshot.Upgrade = &syncthing.UpgradeInfo{Newer: true}
	model = model.openGlobalMenu()
	model.menu.index = len(model.menu.entries) - 1
	content = model.View().Content
	if !strings.Contains(content, "Upgrade Syncthing") {
		t.Fatalf("selected bottom action is outside narrow view:\n%s", content)
	}
}

func TestEditorTextDoesNotTriggerGlobalAction(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model.online = true
	model.surface = surfaceEditor
	model.editor = newEditor("Edit")
	model.editor.loading = false
	model.editor.ignoreFolderID = "folder"
	form, err := newDocumentForm(*model.editor, json.RawMessage(`{"ignore":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	model.editor.form = form
	form.update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	updated, _ := model.updateKey(keyPress('p'))
	model = updated.(Model)
	if value := findFormField(t, form, "ignore").area.Value(); value != "p" {
		t.Fatalf("editor value = %q", value)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.pausedFolders) != 0 || len(client.pausedDevices) != 0 {
		t.Fatal("text input triggered pause action")
	}
}

func TestDownloadProgressEventUpdatesCurrentTransfer(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.applyEvents([]syncthing.Event{{
		Type: "DownloadProgress",
		Data: json.RawMessage(`{"folder":{"path":{"bytesDone":25,"bytesTotal":100}}}`),
	}})
	progress := model.downloadProgress["folder"]["path"]
	if progress.BytesDone != 25 || progress.BytesTotal != 100 {
		t.Fatalf("progress = %#v", progress)
	}
}

func TestOpeningNotificationsDoesNotAcknowledgeThem(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.Config.Options = json.RawMessage(
		`{"unackedNotificationIDs":["firstNotification","secondNotification"]}`)
	model.keepNoticeSelection()
	before := model.notices()
	model.activeTab = notificationsTab
	model = model.openNoticeMenu()
	after := model.notices()
	if len(before) != 2 || len(after) != 2 || model.menu == nil {
		t.Fatalf("notifications changed on open: before=%#v after=%#v", before, after)
	}
}

func TestRestartRequiresNewDaemonStartEvidence(t *testing.T) {
	t.Parallel()
	started := time.Now().Add(-time.Hour).Round(time.Second)
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
	model.operation = "confirm restart"
	model.snapshot.System.StartTime = started
	updated, command := model.updateOperation(operationMsg{
		generation: model.generation, name: "confirm restart", success: "requested",
	})
	model = updated.(Model)
	if command == nil || model.lifecycle != "restart" || model.operation == "" {
		t.Fatalf("restart state = %#v", model)
	}
	updated, _ = model.updateHydration(hydrationMsg{
		generation: model.generation,
		id:         model.hydrationID,
		snapshot: syncthing.Snapshot{
			System: syncthing.SystemStatus{StartTime: started.Add(time.Minute)},
		},
	})
	model = updated.(Model)
	if model.lifecycle != "" || model.operation != "" ||
		!strings.Contains(model.feedback, "completed") {
		t.Fatalf("restart completion state = %#v", model)
	}
}

func TestLeavingConflictTabCancelsTabWork(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "folder"}}
	updated, command := model.selectTab(conflictsTab)
	model = updated.(Model)
	if command == nil || model.viewCtx == nil || !model.conflicts.loading {
		t.Fatal("entering conflict tab did not start cancellable work")
	}
	requestID := model.conflicts.requestID
	viewCtx := model.viewCtx
	updated, _ = model.selectTab(overviewTab)
	model = updated.(Model)
	if viewCtx.Err() == nil || model.conflicts.loading ||
		model.conflicts.requestID == requestID {
		t.Fatal("leaving conflict tab did not cancel and invalidate its work")
	}
}
