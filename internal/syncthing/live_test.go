// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDisposableDaemonWorkflows(t *testing.T) {
	configPath := os.Getenv("SYNCSHELL_TUI_TEST_CONFIG")
	if configPath == "" {
		t.Skip("SYNCSHELL_TUI_TEST_CONFIG is not set")
	}
	requireDisposableConfig(t, configPath)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	target, err := Discover(ctx, DiscoveryOptions{ConfigPath: configPath})
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(target)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	snapshot, err := client.Hydrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Config.Folders) == 0 || len(snapshot.Config.Devices) < 2 {
		t.Fatal("fixture does not contain the expected folder and peer")
	}
	folder := snapshot.Config.Folders[0]
	if err := client.SetFolderPaused(ctx, folder.ID, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		restoreCtx, restoreCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer restoreCancel()
		_ = client.SetFolderPaused(restoreCtx, folder.ID, false)
	})
	document, err := client.Resource(ctx, ResourceFolder, folder.ID)
	if err != nil {
		t.Fatal(err)
	}
	var paused struct {
		Paused bool `json:"paused"`
	}
	if err := json.Unmarshal(document, &paused); err != nil || !paused.Paused {
		t.Fatal("folder pause did not reach the daemon")
	}
	if err := client.SetFolderPaused(ctx, folder.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := client.Scan(ctx, folder.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := client.FolderItems(ctx, ItemsNeeded, folder.ID, "", 1, 10); err != nil {
		t.Fatal(err)
	}
	if folder.Versioning.Type != "" {
		if _, err := client.Versions(ctx, folder.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := client.Browse(ctx, folder.ID, ""); err != nil {
		t.Fatal(err)
	}
	options, err := client.Section(ctx, SectionOptions)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.ReplaceSection(ctx, SectionOptions, options); err != nil {
		t.Fatal(err)
	}
	patterns, err := client.IgnorePatterns(ctx, folder.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.ReplaceIgnorePatterns(ctx, folder.ID, patterns.Ignore); err != nil {
		t.Fatal(err)
	}
	verifyVersionAndRecoveryEndpoints(t, ctx, client, configPath, folder.ID)
	if _, err := client.RecentChanges(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Logs(ctx, time.Time{}); err != nil {
		t.Fatal(err)
	}
	facilities, err := client.LogFacilities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.ReplaceLogLevels(ctx, facilities.Levels); err != nil {
		t.Fatal(err)
	}
	if _, err := client.UsageReport(ctx, max(2, snapshot.System.URVersionMax)); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SYNCSHELL_TUI_TEST_SUPPORT") != "" {
		bundle := filepath.Join(t.TempDir(), "support.zip")
		if err := client.SaveSupportBundle(ctx, bundle); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(bundle); err != nil || info.Size() == 0 || info.Mode().Perm() != 0o600 {
			t.Fatalf("support bundle = %#v, %v", info, err)
		}
	}
	verifyFolderRemovalKeepsFiles(t, ctx, client, folder)
	verifyDeviceRemoval(t, ctx, client, snapshot)
}

func verifyFolderRemovalKeepsFiles(
	t *testing.T,
	ctx context.Context,
	client *Client,
	folder Folder,
) {
	t.Helper()
	document, err := client.Resource(ctx, ResourceFolder, folder.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder.Path, "keep-on-remove.txt")
	if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	restore := func(restoreCtx context.Context) {
		if err := client.AddResource(restoreCtx, ResourceFolder, document); err != nil {
			t.Fatal(err)
		}
	}
	restored := false
	t.Cleanup(func() {
		if !restored {
			restoreCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			restore(restoreCtx)
		}
		_ = os.Remove(path)
	})
	if err := client.DeleteResource(ctx, ResourceFolder, folder.ID); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "keep" {
		t.Fatalf("folder removal changed local files: %q, %v", contents, err)
	}
	restore(ctx)
	restored = true
}

func verifyVersionAndRecoveryEndpoints(
	t *testing.T,
	ctx context.Context,
	client *Client,
	configPath string,
	folderID string,
) {
	t.Helper()
	document, err := client.Resource(ctx, ResourceFolder, folderID)
	if err != nil {
		t.Fatal(err)
	}
	var folder map[string]any
	if err := json.Unmarshal(document, &folder); err != nil {
		t.Fatal(err)
	}
	restore := func(restoreCtx context.Context) {
		if err := client.ReplaceResource(restoreCtx, ResourceFolder, folderID, document); err != nil {
			t.Fatal(err)
		}
	}
	restored := false
	t.Cleanup(func() {
		if !restored {
			restoreCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			restore(restoreCtx)
		}
	})
	folder["versioning"] = map[string]any{"type": "simple", "params": map[string]string{"keep": "5"}}
	versioned, _ := json.Marshal(folder)
	if err := client.ReplaceResource(ctx, ResourceFolder, folderID, versioned); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Versions(ctx, folderID); err != nil {
		t.Fatal(err)
	}
	verifyVersionedFileRestore(t, ctx, client, configPath, folderID)
	folder["type"] = "sendonly"
	sendOnly, _ := json.Marshal(folder)
	if err := client.ReplaceResource(ctx, ResourceFolder, folderID, sendOnly); err != nil {
		t.Fatal(err)
	}
	if err := client.Override(ctx, folderID); err != nil {
		t.Fatal(err)
	}
	folder["type"] = "receiveonly"
	receiveOnly, _ := json.Marshal(folder)
	if err := client.ReplaceResource(ctx, ResourceFolder, folderID, receiveOnly); err != nil {
		t.Fatal(err)
	}
	if err := client.Revert(ctx, folderID); err != nil {
		t.Fatal(err)
	}
	restore(ctx)
	restored = true
}

func verifyVersionedFileRestore(
	t *testing.T,
	ctx context.Context,
	primary *Client,
	configPath string,
	folderID string,
) {
	t.Helper()
	runtimeRoot := filepath.Dir(filepath.Dir(filepath.Dir(configPath)))
	peerConfig := filepath.Join(runtimeRoot, "peer", "home", "config.xml")
	peerTarget, err := Discover(ctx, DiscoveryOptions{ConfigPath: peerConfig})
	if err != nil {
		t.Fatal(err)
	}
	peer, err := NewClient(peerTarget)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	primaryState, err := primary.Hydrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	peerState, err := peer.Hydrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	primaryFolder := folderByID(t, primaryState.Config.Folders, folderID)
	peerFolder := folderByID(t, peerState.Config.Folders, folderID)
	const name = "syncshell-version-live.txt"
	primaryPath := filepath.Join(primaryFolder.Path, name)
	peerPath := filepath.Join(peerFolder.Path, name)
	t.Cleanup(func() {
		_ = os.Remove(primaryPath)
		_ = os.Remove(peerPath)
	})
	if err := os.WriteFile(primaryPath, []byte("first version"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := primary.Scan(ctx, folderID, name); err != nil {
		t.Fatal(err)
	}
	waitForContents(t, ctx, peerPath, "first version")
	if err := os.WriteFile(peerPath, []byte("second version"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := peer.Scan(ctx, folderID, name); err != nil {
		t.Fatal(err)
	}
	waitForContents(t, ctx, primaryPath, "second version")
	version := waitForVersion(t, ctx, primary, folderID, name)
	remoteID := ""
	for _, device := range primaryState.Config.Devices {
		if device.DeviceID != primaryState.System.MyID {
			remoteID = device.DeviceID
			break
		}
	}
	if remoteID == "" {
		t.Fatal("primary fixture has no remote device")
	}
	if err := primary.SetDevicePaused(ctx, remoteID, true); err != nil {
		t.Fatal(err)
	}
	paused := true
	t.Cleanup(func() {
		if paused {
			resumeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = primary.SetDevicePaused(resumeCtx, remoteID, false)
		}
	})
	failures, err := primary.RestoreVersions(ctx, folderID,
		RestoreSelection{name: version.VersionTime})
	if err != nil || len(failures) != 0 {
		t.Fatalf("restore version = %#v, %v", failures, err)
	}
	contents, err := os.ReadFile(primaryPath)
	if err != nil || string(contents) != "first version" {
		remaining, _ := primary.Versions(ctx, folderID)
		t.Fatalf("restored contents = %q, %v; selected=%#v remaining=%#v",
			contents, err, version, remaining[name])
	}
	if err := primary.Scan(ctx, folderID, name); err != nil {
		t.Fatal(err)
	}
	if err := primary.SetDevicePaused(ctx, remoteID, false); err != nil {
		t.Fatal(err)
	}
	paused = false
	waitForContents(t, ctx, peerPath, "first version")
}

func folderByID(t *testing.T, folders []Folder, folderID string) Folder {
	t.Helper()
	for _, folder := range folders {
		if folder.ID == folderID {
			return folder
		}
	}
	t.Fatalf("folder %s is missing", folderID)
	return Folder{}
}

func waitForContents(t *testing.T, ctx context.Context, path, expected string) {
	t.Helper()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		contents, err := os.ReadFile(path)
		if err == nil && string(contents) == expected {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%s did not contain %q", path, expected)
		case <-ticker.C:
		}
	}
}

func waitForVersion(
	t *testing.T,
	ctx context.Context,
	client *Client,
	folderID string,
	name string,
) FileVersion {
	t.Helper()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		versions, err := client.Versions(ctx, folderID)
		if err == nil && len(versions[name]) > 0 {
			return versions[name][0]
		}
		select {
		case <-ctx.Done():
			t.Fatalf("version for %s did not become available: %v", name, err)
		case <-ticker.C:
		}
	}
}

func requireDisposableConfig(t *testing.T, configPath string) {
	t.Helper()
	root := filepath.Dir(filepath.Dir(configPath))
	marker := filepath.Join(root, ".syncshell-port-fixture")
	if info, err := os.Stat(marker); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("live test requires the disposable fixture marker at %s", marker)
	}
}

func verifyDeviceRemoval(t *testing.T, ctx context.Context, client *Client, snapshot Snapshot) {
	t.Helper()
	var remote Device
	for _, device := range snapshot.Config.Devices {
		if device.DeviceID != snapshot.System.MyID {
			remote = device
			break
		}
	}
	if remote.DeviceID == "" {
		t.Fatal("fixture remote device is missing")
	}
	deviceDocument, err := client.Resource(ctx, ResourceDevice, remote.DeviceID)
	if err != nil {
		t.Fatal(err)
	}
	folderDocuments := make(map[string]json.RawMessage)
	for _, folder := range snapshot.Config.Folders {
		document, readErr := client.Resource(ctx, ResourceFolder, folder.ID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		folderDocuments[folder.ID] = document
	}
	restore := func(restoreCtx context.Context) {
		if err := client.AddResource(restoreCtx, ResourceDevice, deviceDocument); err != nil {
			t.Fatal(err)
		}
		for folderID, document := range folderDocuments {
			if err := client.ReplaceResource(restoreCtx, ResourceFolder, folderID, document); err != nil {
				t.Fatal(err)
			}
		}
	}
	restored := false
	t.Cleanup(func() {
		if !restored {
			restoreCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			restore(restoreCtx)
		}
	})
	if err := client.DeleteResource(ctx, ResourceDevice, remote.DeviceID); err != nil {
		t.Fatal(err)
	}
	for _, folder := range snapshot.Config.Folders {
		document, readErr := client.Resource(ctx, ResourceFolder, folder.ID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		var current Folder
		if err := json.Unmarshal(document, &current); err != nil {
			t.Fatal(err)
		}
		for _, member := range current.Devices {
			if member.DeviceID == remote.DeviceID {
				t.Fatal("device removal retained a folder membership")
			}
		}
	}
	restore(ctx)
	restored = true
}
