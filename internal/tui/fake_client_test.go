// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// fakeClient is a small Syncthing. It answers from its fields, keeps what is
// written, ends a request with its context, and lets one fail on demand.
type fakeClient struct {
	snapshot       syncthing.Snapshot // Config comes from configDocument, if set
	detailsErr     error
	configDocument json.RawMessage
	resource       json.RawMessage // a folder or device outside configDocument
	defaults       json.RawMessage // of a new folder or device
	defaultIgnores json.RawMessage
	ignores        []string                           // of every folder
	tree           map[string][]syncthing.BrowseEntry // directory -> entries, of every folder
	needed         []syncthing.FileItem
	failed         []syncthing.FileItem
	files          map[string]syncthing.FileInfo
	asked          []string // paths of FileInfo
	config         string   // set if the files are on this disk
	versions       syncthing.Versions
	ignored        syncthing.IgnoredEntries
	failures       syncthing.RestoreFailures // of a restore of versions

	writes []string // "what where with what", in order
	cutOff []string // writes whose request was cancelled before it arrived
	refuse string   // the first write that starts like this fails
	failIn int      // the request with this number from now on fails, 0 for none
	stuck  bool     // it says yes to a restart, but never starts again

	mu           sync.Mutex
	events       []syncthing.Event
	eventTypes   []string
	quiet        time.Duration // how long a poll without news stays open
	blockEvents  bool
	eventActive  int
	eventMaximum int
	eventStarted chan struct{}
}

var errRequest = errors.New("HTTP 500")

// request is one request that arrives at Syncthing, or does not.
func (f *fakeClient) request(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.failIn > 0 {
		if f.failIn--; f.failIn == 0 {
			return errRequest
		}
	}
	return nil
}

func (f *fakeClient) write(ctx context.Context, what string, body any) error {
	if err := f.request(ctx); err != nil {
		if errors.Is(err, context.Canceled) {
			f.cutOff = append(f.cutOff, what)
		}
		return err
	}
	if body != nil {
		text, _ := json.Marshal(body)
		what += " " + string(text)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != "" && strings.HasPrefix(what, f.refuse) {
		f.refuse = ""
		return errRequest
	}
	f.writes = append(f.writes, what)
	return nil
}

// edit changes configDocument, so that a later read answers like the real one.
func (f *fakeClient) edit(change func(config map[string]any)) {
	var config map[string]any
	if json.Unmarshal(f.configDocument, &config) != nil {
		return
	}
	change(config)
	f.configDocument, _ = json.Marshal(config)
}

// editItem changes the folder or device with that ID.
func (f *fakeClient) editItem(kind syncthing.ResourceKind, id string, change func(map[string]any)) {
	f.edit(func(config map[string]any) {
		for _, item := range anySlice(config[string(kind)+"s"]) {
			if fields, _ := item.(map[string]any); fields["id"] == id || fields["deviceID"] == id {
				change(fields)
			}
		}
	})
}

// editSection finds a section such as "ldap" or "defaults/folder".
func (f *fakeClient) editSection(section syncthing.ConfigSection, change func(parent map[string]any, name string)) {
	f.edit(func(config map[string]any) {
		parent, name, nested := strings.Cut(string(section), "/")
		if !nested {
			change(config, parent)
		} else if inner, ok := config[parent].(map[string]any); ok {
			change(inner, name)
		}
	})
}

func set(item map[string]any, fields map[string]json.RawMessage) {
	for key, raw := range fields {
		var value any
		_ = json.Unmarshal(raw, &value)
		item[key] = value
	}
}

func (f *fakeClient) Endpoint() string   { return "http://127.0.0.1:8384" }
func (f *fakeClient) ConfigPath() string { return f.config }
func (f *fakeClient) Local() bool        { return true }

func (f *fakeClient) SystemPaths(ctx context.Context) (syncthing.SystemPaths, error) {
	return syncthing.SystemPaths{}, f.request(ctx)
}

func (f *fakeClient) Hydrate(ctx context.Context, types []string) (syncthing.Snapshot, error) {
	snapshot, err := f.HydrateBase(ctx, types)
	if err != nil {
		return snapshot, err
	}
	err = f.HydrateDetails(ctx, &snapshot)
	f.HydrateFolders(ctx, &snapshot)
	return snapshot, err
}

func (f *fakeClient) HydrateBase(ctx context.Context, _ []string) (syncthing.Snapshot, error) {
	if err := f.request(ctx); err != nil {
		return syncthing.Snapshot{}, err
	}
	snapshot := syncthing.Snapshot{Config: f.snapshot.Config, System: f.snapshot.System}
	if f.configDocument != nil {
		snapshot.Config = syncthing.Config{}
		return snapshot, json.Unmarshal(f.configDocument, &snapshot.Config)
	}
	return snapshot, nil
}

func (f *fakeClient) HydrateDetails(ctx context.Context, snapshot *syncthing.Snapshot) error {
	if err := cmp.Or(f.detailsErr, f.request(ctx)); err != nil {
		return err
	}
	base := *snapshot
	*snapshot = f.snapshot
	snapshot.Config, snapshot.System = base.Config, base.System
	snapshot.FolderStatus, snapshot.Completion = base.FolderStatus, base.Completion
	return nil
}

func (f *fakeClient) HydrateFolders(_ context.Context, snapshot *syncthing.Snapshot) {
	snapshot.FolderStatus = maps.Clone(f.snapshot.FolderStatus)
}

func (f *fakeClient) DeviceProgress(ctx context.Context, device string, folders []string) (map[string]syncthing.Completion, error) {
	progress := map[string]syncthing.Completion{}
	for _, folder := range folders {
		if one, ok := f.snapshot.Completion[device][folder]; ok {
			progress[folder] = one
		}
	}
	return progress, f.request(ctx)
}

// Events returns what is there. blockEvents keeps the poll open instead, like
// the real one without news.
func (f *fakeClient) Events(ctx context.Context, since int64, _, _ int, types []string) ([]syncthing.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.eventTypes = types
	if !f.blockEvents {
		if len(f.events) == 0 {
			time.Sleep(f.quiet)
		}
		return f.events, ctx.Err()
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

func (f *fakeClient) ConfigDocument(ctx context.Context) (json.RawMessage, error) {
	if f.configDocument == nil {
		return json.RawMessage(`{"folders":[],"devices":[],"options":{},"gui":{}}`), f.request(ctx)
	}
	return f.configDocument, f.request(ctx)
}

func (f *fakeClient) Resource(ctx context.Context, _ syncthing.ResourceKind, id string) (json.RawMessage, error) {
	if err := f.request(ctx); err != nil {
		return nil, err
	}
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

func (f *fakeClient) DefaultResource(ctx context.Context, _ syncthing.ResourceKind) (json.RawMessage, error) {
	if f.defaults == nil {
		return json.RawMessage(`{}`), f.request(ctx)
	}
	return f.defaults, f.request(ctx)
}

func (f *fakeClient) Section(ctx context.Context, section syncthing.ConfigSection) (json.RawMessage, error) {
	if section == syncthing.SectionDefaultIgnores && f.defaultIgnores != nil {
		return f.defaultIgnores, f.request(ctx)
	}
	document := json.RawMessage(`{}`)
	f.editSection(section, func(parent map[string]any, name string) {
		if parent[name] != nil {
			document, _ = json.Marshal(parent[name])
		}
	})
	return document, f.request(ctx)
}

// ValidateDeviceID takes any spelling, like Syncthing, and answers an empty ID
// for one that is wrong.
func (f *fakeClient) ValidateDeviceID(ctx context.Context, id string) (string, error) {
	if id == "nonsense" {
		return "", f.request(ctx)
	}
	return strings.ToUpper(strings.ReplaceAll(id, " ", "")), f.request(ctx)
}

func (f *fakeClient) RandomString(ctx context.Context, _ int) (string, error) {
	return "generated", f.request(ctx)
}

func (f *fakeClient) IgnorePatterns(ctx context.Context, _ string) (syncthing.IgnorePatterns, error) {
	return syncthing.IgnorePatterns{Ignore: f.ignores}, f.request(ctx)
}

func (f *fakeClient) Themes(ctx context.Context) ([]string, error) { return nil, f.request(ctx) }

func (f *fakeClient) IgnoredEntries(ctx context.Context) (syncthing.IgnoredEntries, error) {
	return f.ignored, f.request(ctx)
}

func (f *fakeClient) Versions(ctx context.Context, _ string) (syncthing.Versions, error) {
	return f.versions, f.request(ctx)
}

func (f *fakeClient) RecentChanges(ctx context.Context, _ int) ([]syncthing.Event, error) {
	return nil, f.request(ctx)
}

func (f *fakeClient) Connections(ctx context.Context) (syncthing.Connections, error) {
	return f.snapshot.Connections, f.request(ctx)
}

func (f *fakeClient) Logs(ctx context.Context, _ time.Time) (syncthing.LogResponse, error) {
	return syncthing.LogResponse{Messages: []syncthing.LogEntry{{When: time.Now(), Level: "INFO", Message: "ready"}}}, f.request(ctx)
}

func (f *fakeClient) FolderItems(ctx context.Context, kind syncthing.ItemKind, _, _ string, _, _ int) (syncthing.ItemPage, error) {
	page := syncthing.ItemPage{Files: []syncthing.FileItem{{Name: "changed.txt"}}}
	if kind == syncthing.ItemsNeeded {
		page = syncthing.ItemPage{Queued: []syncthing.FileItem{{Name: "queued.txt"}}, Rest: f.needed}
	}
	if kind == syncthing.ItemsFailed {
		page.Errors = f.failed
	}
	return page, f.request(ctx)
}

func (f *fakeClient) Browse(ctx context.Context, _, _ string) ([]syncthing.BrowseEntry, error) {
	return nil, f.request(ctx)
}

func (f *fakeClient) BrowseDirectory(ctx context.Context, _, directory string) ([]syncthing.BrowseEntry, error) {
	return f.tree[directory], f.request(ctx)
}

func (f *fakeClient) FileInfo(ctx context.Context, _, path string) (syncthing.FileInfo, error) {
	f.mu.Lock()
	f.asked = append(f.asked, path)
	f.mu.Unlock()
	return f.files[path], f.request(ctx)
}

func (f *fakeClient) SetFolderPaused(ctx context.Context, id string, paused bool) error {
	return f.setPaused(ctx, syncthing.ResourceFolder, id, paused)
}

func (f *fakeClient) SetDevicePaused(ctx context.Context, id string, paused bool) error {
	return f.setPaused(ctx, syncthing.ResourceDevice, id, paused)
}

func (f *fakeClient) setPaused(ctx context.Context, kind syncthing.ResourceKind, id string, paused bool) error {
	if err := f.write(ctx, fmt.Sprintf("pause %s/%s", kind, id), paused); err != nil {
		return err
	}
	f.editItem(kind, id, func(item map[string]any) { item["paused"] = paused })
	return nil
}

func (f *fakeClient) SetResourcesPaused(ctx context.Context, kind syncthing.ResourceKind, ids []string, paused bool) error {
	if err := f.write(ctx, fmt.Sprintf("pause %ss", kind), paused); err != nil {
		return err
	}
	for _, id := range ids {
		f.editItem(kind, id, func(item map[string]any) { item["paused"] = paused })
	}
	return nil
}

func (f *fakeClient) EnableWatchers(ctx context.Context, folders []syncthing.Folder) syncthing.BulkFailures {
	failures := syncthing.BulkFailures{}
	for _, folder := range folders {
		if err := f.write(ctx, "watch "+folder.ID, nil); err != nil {
			failures[folder.ID] = err.Error()
		}
	}
	return failures
}

func (f *fakeClient) Scan(ctx context.Context, id, _ string) error {
	return f.write(ctx, "scan "+id, nil)
}

func (f *fakeClient) Override(ctx context.Context, id string) error {
	return f.write(ctx, "override "+id, nil)
}

func (f *fakeClient) Revert(ctx context.Context, id string) error {
	return f.write(ctx, "revert "+id, nil)
}

func (f *fakeClient) Restart(ctx context.Context) error {
	if err := f.write(ctx, "restart", nil); err != nil {
		return err
	}
	if !f.stuck {
		f.snapshot.System.StartTime = time.Now()
	}
	return nil
}

func (f *fakeClient) Shutdown(ctx context.Context) error { return f.write(ctx, "shutdown", nil) }

func (f *fakeClient) AddResource(ctx context.Context, kind syncthing.ResourceKind, document json.RawMessage) error {
	if err := f.write(ctx, "add "+string(kind), document); err != nil {
		return err
	}
	f.edit(func(config map[string]any) {
		var item any
		_ = json.Unmarshal(document, &item)
		config[string(kind)+"s"] = append(anySlice(config[string(kind)+"s"]), item)
	})
	return nil
}

func (f *fakeClient) DeleteResource(ctx context.Context, kind syncthing.ResourceKind, id string) error {
	if err := f.write(ctx, "delete "+string(kind)+"/"+id, nil); err != nil {
		return err
	}
	f.edit(func(config map[string]any) {
		config[string(kind)+"s"] = slices.DeleteFunc(anySlice(config[string(kind)+"s"]), func(item any) bool {
			fields, _ := item.(map[string]any)
			return fields["id"] == id || fields["deviceID"] == id
		})
	})
	return nil
}

func (f *fakeClient) ReplaceSection(ctx context.Context, section syncthing.ConfigSection, document json.RawMessage) error {
	if err := f.write(ctx, "replace "+string(section), document); err != nil {
		return err
	}
	f.editSection(section, func(parent map[string]any, name string) {
		var value any
		_ = json.Unmarshal(document, &value)
		parent[name] = value
	})
	return nil
}

func (f *fakeClient) PatchConfig(ctx context.Context, fields map[string]json.RawMessage) error {
	if err := f.write(ctx, "patch config", fields); err != nil {
		return err
	}
	f.edit(func(config map[string]any) { set(config, fields) })
	return nil
}

func (f *fakeClient) PatchSection(ctx context.Context, section syncthing.ConfigSection, fields map[string]json.RawMessage) error {
	if err := f.write(ctx, "patch "+string(section), fields); err != nil {
		return err
	}
	f.edit(func(config map[string]any) {
		if values, ok := config[string(section)].(map[string]any); ok {
			set(values, fields)
		}
	})
	return nil
}

func (f *fakeClient) PatchResource(ctx context.Context, kind syncthing.ResourceKind, id string, fields map[string]json.RawMessage) error {
	if err := f.write(ctx, "patch "+string(kind)+"/"+id, fields); err != nil {
		return err
	}
	f.editItem(kind, id, func(item map[string]any) { set(item, fields) })
	return nil
}

func (f *fakeClient) ReplaceIgnorePatterns(ctx context.Context, id string, patterns []string) error {
	if err := f.write(ctx, "ignores "+id, patterns); err != nil {
		return err
	}
	f.ignores = patterns
	return nil
}

// RestoreVersions takes the restored versions out of the archive, like the real
// one.
func (f *fakeClient) RestoreVersions(ctx context.Context, id string, picked syncthing.RestoreSelection) (syncthing.RestoreFailures, error) {
	if err := f.write(ctx, "restore "+id, picked); err != nil {
		return nil, err
	}
	left := syncthing.Versions{}
	for path, versions := range f.versions {
		at, restored := picked[path]
		if _, failed := f.failures[path]; restored && !failed {
			versions = slices.DeleteFunc(slices.Clone(versions), func(one syncthing.FileVersion) bool { return one.VersionTime.Equal(at) })
		}
		if len(versions) > 0 {
			left[path] = versions
		}
	}
	f.versions = left
	return f.failures, nil
}

func (f *fakeClient) Prioritize(ctx context.Context, id, name string, _, _ int) (syncthing.ItemPage, error) {
	return syncthing.ItemPage{Queued: []syncthing.FileItem{{Name: name}}}, f.write(ctx, "prioritize "+id+"/"+name, nil)
}

func (f *fakeClient) ShareFolder(ctx context.Context, folderID, deviceID string) error {
	return f.write(ctx, "share "+folderID+" with "+deviceID, nil)
}

func (f *fakeClient) IgnorePending(ctx context.Context, deviceID, folderID, _, _, _ string) error {
	return f.write(ctx, "ignore "+deviceID+"/"+folderID, nil)
}

func (f *fakeClient) DismissPending(ctx context.Context, deviceID, folderID string) error {
	return f.write(ctx, "dismiss "+deviceID+"/"+folderID, nil)
}

func (f *fakeClient) UnignoreDevice(ctx context.Context, id string) error {
	return f.write(ctx, "unignore "+id, nil)
}

func (f *fakeClient) UnignoreFolder(ctx context.Context, deviceID, folderID string) error {
	return f.write(ctx, "unignore "+deviceID+"/"+folderID, nil)
}

func (f *fakeClient) AcknowledgeNotification(ctx context.Context, id string) error {
	return f.write(ctx, "acknowledge "+id, nil)
}

func (f *fakeClient) ClearErrors(ctx context.Context) error { return f.write(ctx, "clear errors", nil) }

func (f *fakeClient) SetUsageReporting(ctx context.Context, _ int, accepted bool) error {
	return f.write(ctx, "usage reporting", accepted)
}

func (f *fakeClient) SetNotificationOption(ctx context.Context, id, option string, enabled bool) error {
	return f.write(ctx, "answer "+id+" "+option, enabled)
}

// clientModel is connected to client; nothing is loaded.
func clientModel(client *fakeClient) Model {
	m := New(context.Background(), client, Options{})
	m.loading, m.link = false, linkOnline
	m.focus = foldersFocus // most tests are about the lists
	return m
}

// coloredModel draws with colors. Without them all roles look the same, and a
// test that compares two of them cannot fail.
func coloredModel() Model {
	m, _ := clientModel(&fakeClient{}).update(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	return m
}

// slotModel is online with one folder and a pending "Restart needed" notice.
func width(line string) int { return ansi.StringWidth(line) }

func slotModel() Model {
	m := clientModel(&fakeClient{})
	m.updatedAt = time.Now()
	m.width, m.height = 120, bannerHeight-1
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
