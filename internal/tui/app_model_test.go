// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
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
	if updatedModel := updated; updatedModel.folderID != "beta" ||
		updatedModel.deviceID != "REMOTE" {
		t.Fatalf("selection = %q, %q", updatedModel.folderID, updatedModel.deviceID)
	}
}

func TestPauseCommandCapturesSelectedIdentity(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.link = linkOnline
	model.loading = false
	model.folderID = "alpha"
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "alpha"}, {ID: "beta"}}

	updated, command := model.updateKey(keyPress('p'))
	model = updated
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
	if command != nil || updated.snapshot.System.MyID != "" {
		t.Fatal("late hydration changed current state")
	}
}

func TestEventCommandDetectsFullPageAsGap(t *testing.T) {
	t.Parallel()
	full := make([]syncthing.Event, eventLimit)
	for index := range full {
		full[index].ID = int64(11 + index)
	}
	client := &fakeClient{events: full}
	message := pollEventsCmd(context.Background(), client, 1, 10)().(eventsMsg)
	if !message.gap || message.cursor != full[len(full)-1].ID {
		t.Fatalf("full page gap = %v, cursor = %d", message.gap, message.cursor)
	}
	if !slices.Equal(client.eventTypes, eventTypes) {
		t.Fatalf("event filter = %v", client.eventTypes)
	}
	client.events = []syncthing.Event{{ID: 500}}
	message = pollEventsCmd(context.Background(), client, 1, 10)().(eventsMsg)
	if message.gap {
		t.Fatal("skipped filtered event IDs were treated as a gap")
	}
}

func TestPayloadEventsPatchSnapshotWithoutReload(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {State: "idle"}}
	model.snapshot.Completion = map[string]map[string]syncthing.Completion{}
	reload := model.applyEvents([]syncthing.Event{
		{Type: "StateChanged", Data: json.RawMessage(`{"folder":"docs","to":"syncing"}`)},
		{Type: "FolderCompletion", Data: json.RawMessage(
			`{"folder":"docs","device":"REMOTE","completion":42,"needBytes":7}`)},
		{Type: "FolderSummary", Data: json.RawMessage(
			`{"folder":"music","summary":{"state":"scanning"}}`)},
	})
	completion := model.snapshot.Completion["REMOTE"]["docs"]
	if reload || model.snapshot.FolderStatus["docs"].State != "syncing" ||
		model.snapshot.FolderStatus["music"].State != "scanning" ||
		completion.Completion != 42 || completion.NeedBytes != 7 {
		t.Fatalf("reload = %v, snapshot = %#v", reload, model.snapshot)
	}
	if !model.applyEvents([]syncthing.Event{{Type: "ConfigSaved"}}) {
		t.Fatal("config change did not request a reload")
	}
}

func TestEventReloadWaitsForRefreshInterval(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.updatedAt = time.Now()
	reconcile := model.reconcileID
	updated, _ := model.updateEvents(eventsMsg{
		generation: model.generation,
		events:     []syncthing.Event{{ID: 1, Type: "ConfigSaved"}},
		cursor:     1,
	})
	if updated.loading || updated.reconcileID == reconcile {
		t.Fatalf("loading = %v, reconcile scheduled = %v",
			updated.loading, updated.reconcileID != reconcile)
	}
	updated.updatedAt = time.Now().Add(-eventRefreshInterval)
	updated, _ = updated.updateEvents(eventsMsg{
		generation: updated.generation,
		events:     []syncthing.Event{{ID: 2, Type: "ConfigSaved"}},
		cursor:     2,
	})
	if !updated.loading {
		t.Fatal("reload did not start after the refresh interval")
	}
}

func TestInterruptQuitsWhileMenuIsOpen(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.task = &actionMenu{title: "Actions", entries: []actionEntry{{label: "One"}}}
	updated, command := model.updateKey(tea.KeyPressMsg(tea.Key{
		Code: 'c', Mod: tea.ModCtrl,
	}))
	if command == nil {
		t.Fatal("interrupt did not return a quit command")
	}
	if _, ok := command().(tea.QuitMsg); !ok {
		t.Fatal("interrupt command did not quit")
	}
	if updated.ctx.Err() == nil {
		t.Fatal("interrupt did not cancel network context")
	}
}

func TestShellExposesTabsAndSanitizesDaemonText(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.link = linkOnline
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
	model, load := model.openResourceEditor(syncthing.ResourceFolder, "alpha")
	loaded := load().(editorLoadedMsg)
	model, _ = model.updateEditorLoaded(loaded)
	setFormField(t, model.editor().form, "label", "Mine")
	client.mu.Lock()
	client.resource = json.RawMessage(`{"id":"alpha","label":"External","path":"/data"}`)
	client.mu.Unlock()
	model, save := model.saveEditor()
	saved := save().(editorSavedMsg)
	if !errors.Is(saved.err, errConfigChanged) {
		t.Fatalf("save result = %#v", saved)
	}
	model, _ = model.updateEditorSaved(saved)
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.replacements != 0 || model.editor().err == nil {
		t.Fatal("stale draft replaced external configuration")
	}
}

func TestNarrowViewsKeepSelectionVisible(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.link = linkOnline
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

func TestEditorTextDoesNotTriggerGlobalAction(t *testing.T) {
	t.Parallel()
	client := &fakeClient{}
	model := New(context.Background(), client, Options{})
	model.loading = false
	model.link = linkOnline
	model.task = &editorState{title: "Edit", loading: true, requestID: 1}
	model.editor().loading = false
	model.editor().ignoreFolderID = "folder"
	form, err := newDocumentForm(*model.editor(), json.RawMessage(`{"ignore":[]}`), formContext{})
	if err != nil {
		t.Fatal(err)
	}
	model.editor().form = form
	form.update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	updated, _ := model.updateKey(keyPress('p'))
	model = updated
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
	if len(before) != 2 || len(after) != 2 || model.menu() == nil {
		t.Fatalf("notifications changed on open: before=%#v after=%#v", before, after)
	}
}

func TestRestartRequiresNewDaemonStartEvidence(t *testing.T) {
	t.Parallel()
	started := time.Now().Add(-time.Hour).Round(time.Second)
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.link = linkOnline
	model.operation = "confirm restart"
	model.snapshot.System.StartTime = started
	updated, command := model.updateOperation(operationMsg{
		generation: model.generation, name: "confirm restart", success: "requested",
		lifecycle: "restart",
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

func TestLeavingConflictTabCancelsTabWork(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.updatedAt = time.Now()
	model.loading = false
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "folder"}}
	updated, command := model.selectTab(conflictsTab)
	model = updated
	if command == nil || model.viewCtx == nil || !model.conflicts.loading {
		t.Fatal("entering conflict tab did not start cancellable work")
	}
	requestID := model.conflicts.requestID
	viewCtx := model.viewCtx
	updated, _ = model.selectTab(overviewTab)
	model = updated
	if viewCtx.Err() == nil || model.conflicts.loading ||
		model.conflicts.requestID == requestID {
		t.Fatal("leaving conflict tab did not cancel and invalidate its work")
	}
}

func TestQuitKeysConfirmUnsavedEditorChanges(t *testing.T) {
	t.Parallel()
	for _, key := range []tea.KeyPressMsg{
		{Code: 'q', Text: "q"},
		{Code: 'c', Mod: tea.ModCtrl},
	} {
		model := New(context.Background(), &fakeClient{}, Options{})
		model.task = &editorState{form: &formState{
			baseline: map[string]any{"edited": true},
			initial:  json.RawMessage(`{"edited":false}`),
		}}
		updated, command := model.updateKey(key)
		if command != nil || updated.editor() == nil || !updated.editor().discardConfirm {
			t.Fatalf("%s left editor %#v with command %v", key, updated.editor(), command)
		}
	}
}

func TestQuitKeyLeavesWithoutUnsavedChanges(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.task = &editorState{}
	_, command := model.updateKey(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if command == nil {
		t.Fatal("q did not quit a clean editor")
	}
	if _, ok := command().(tea.QuitMsg); !ok {
		t.Fatal("q did not return the quit command")
	}
}

func TestInputClearsFeedbackSoHintsReturn(t *testing.T) {
	t.Parallel()
	for name, message := range map[string]tea.Msg{
		"key":   tea.KeyPressMsg{Code: 'j', Text: "j"},
		"click": tea.MouseClickMsg{Button: tea.MouseLeft},
	} {
		model := New(context.Background(), &fakeClient{}, Options{})
		model.feedback = footerNote{text: "Configuration saved", role: roleSuccess}
		updated, _ := model.Update(message)
		if got := updated.(Model).feedback.text; got != "" {
			t.Errorf("%s kept feedback %q", name, got)
		}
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

func TestVersionDateFilterAppliesWithoutPathFilter(t *testing.T) {
	t.Parallel()
	day := func(value int) time.Time { return time.Date(2026, 1, value, 0, 0, 0, 0, time.UTC) }
	older := syncthing.FileVersion{VersionTime: day(1)}
	newer := syncthing.FileVersion{VersionTime: day(20)}
	state := &versionsState{
		filter: textinput.New(),
		from:   day(10),
		files: []versionFile{
			{path: "both.txt", versions: []syncthing.FileVersion{newer, older}},
			{path: "old.txt", versions: []syncthing.FileVersion{older}},
		},
	}
	model := New(context.Background(), &fakeClient{}, Options{})
	model.task = state

	files := model.filteredVersionFiles()
	if len(files) != 1 || files[0].path != "both.txt" || len(files[0].versions) != 1 ||
		!files[0].versions[0].VersionTime.Equal(day(20)) {
		t.Fatalf("from filter = %#v", files)
	}

	state.from, state.to = time.Time{}, day(10)
	if files = model.filteredVersionFiles(); len(files) != 2 ||
		len(files[0].versions) != 1 || !files[0].versions[0].VersionTime.Equal(day(1)) {
		t.Fatalf("to filter = %#v", files)
	}

	state.to = time.Time{}
	if files = model.filteredVersionFiles(); len(files) != 2 || len(files[0].versions) != 2 {
		t.Fatalf("unfiltered = %#v", files)
	}
}

func TestFolderStatusRolesFollowOmarchy(t *testing.T) {
	t.Parallel()
	shared := []syncthing.FolderDevice{{DeviceID: "a"}, {DeviceID: "b"}}
	for name, test := range map[string]struct {
		folder syncthing.Folder
		status syncthing.FolderStatus
		want   statusRole
	}{
		"up to date": {syncthing.Folder{Devices: shared}, syncthing.FolderStatus{State: "idle"}, roleSuccess},
		"paused":     {syncthing.Folder{Paused: true}, syncthing.FolderStatus{State: "idle"}, roleWarning},
		"syncing":    {syncthing.Folder{}, syncthing.FolderStatus{State: "syncing"}, roleWarning},
		"preparing":  {syncthing.Folder{}, syncthing.FolderStatus{State: "sync-preparing"}, roleWarning},
		"scanning":   {syncthing.Folder{}, syncthing.FolderStatus{State: "scanning"}, roleWarning},
		"waiting":    {syncthing.Folder{}, syncthing.FolderStatus{State: "scan-waiting"}, roleWarning},
		"out of sync": {
			syncthing.Folder{Devices: shared},
			syncthing.FolderStatus{State: "idle", NeedTotalItems: 2}, roleWarning,
		},
		"stopped":  {syncthing.Folder{}, syncthing.FolderStatus{State: "error"}, roleDanger},
		"errored":  {syncthing.Folder{}, syncthing.FolderStatus{State: "idle", Error: "bad"}, roleDanger},
		"failed":   {syncthing.Folder{}, syncthing.FolderStatus{State: "idle", PullErrors: 1}, roleDanger},
		"unknown":  {syncthing.Folder{}, syncthing.FolderStatus{}, roleMuted},
		"unshared": {syncthing.Folder{}, syncthing.FolderStatus{State: "idle"}, roleMuted},
	} {
		if got := folderStatus(test.folder, test.status).role; got != test.want {
			t.Errorf("%s role = %d, want %d", name, got, test.want)
		}
	}
}

func TestDeviceStatusRolesFollowOmarchy(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.System.MyID = "local"
	model.snapshot.Connections.Connections = map[string]syncthing.Connection{
		"synced": {Connected: true}, "syncing": {Connected: true},
	}
	model.snapshot.Completion = map[string]map[string]syncthing.Completion{
		"syncing": {"f": {GlobalBytes: 10, NeedBytes: 5}},
	}
	model.snapshot.DeviceStats = map[string]syncthing.DeviceStats{
		"inactive": {LastSeen: time.Now().Add(-30 * 24 * time.Hour)},
	}
	for _, test := range []struct {
		device syncthing.Device
		want   statusRole
	}{
		{syncthing.Device{DeviceID: "local"}, roleSuccess},
		{syncthing.Device{DeviceID: "synced"}, roleSuccess},
		{syncthing.Device{DeviceID: "syncing"}, roleWarning},
		{syncthing.Device{DeviceID: "synced", Paused: true}, roleWarning},
		{syncthing.Device{DeviceID: "gone"}, roleMuted},
		{syncthing.Device{DeviceID: "inactive"}, roleMuted},
	} {
		if got := model.deviceStatus(test.device).role; got != test.want {
			t.Errorf("%+v role = %d, want %d", test.device, got, test.want)
		}
	}
}

func TestFeedbackFooterUsesItsRole(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model, _ = model.update(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	for _, role := range []statusRole{roleSuccess, roleWarning, roleDanger} {
		model.feedback = footerNote{text: "message", role: role}
		if footer := model.footerView(80); !strings.Contains(footer, model.roleStyle(role).Render("message")) {
			t.Errorf("role %d footer = %q", role, footer)
		}
	}
	if model.roleStyle(roleDanger).Render("x") == model.roleStyle(roleSuccess).Render("x") {
		t.Fatal("danger and success feedback look the same")
	}
}

func TestHeaderReportsLinkState(t *testing.T) {
	t.Parallel()
	tests := []struct {
		link    linkState
		updated bool
		err     error
		want    string
	}{
		{linkDown, false, nil, "CONNECTING"},
		{linkDown, false, errors.New("refused"), "OFFLINE"},
		{linkDown, true, errors.New("refused"), "STALE"},
		{linkOnline, true, nil, "CONNECTED"},
		{linkReconnect, true, nil, "RECONNECT"},
		{linkShutdown, true, nil, "SHUTDOWN"},
	}
	for _, test := range tests {
		model := New(context.Background(), &fakeClient{}, Options{})
		model.link, model.linkErr = test.link, test.err
		if test.updated {
			model.updatedAt = time.Now()
		}
		if header := model.headerView(120); !strings.Contains(header, test.want) {
			t.Errorf("link %d updated %v err %v: header %q lacks %s",
				test.link, test.updated, test.err, header, test.want)
		}
	}
}
