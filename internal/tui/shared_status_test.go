// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"testing"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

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
		"starting":   {syncthing.Folder{}, syncthing.FolderStatus{State: "starting"}, roleWarning},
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

// When the peer paused a shared folder, the
// device stayed "Syncing 91%" for ever.
func TestFolderPausedOnThePeerDoesNotKeepItSyncing(t *testing.T) {
	t.Parallel()
	completion, _, _ := deviceCompletion(map[string]syncthing.Completion{
		"docs":   {GlobalBytes: 100, NeedBytes: 9, NeedItems: 1, RemoteState: "paused"},
		"photos": {GlobalBytes: 100, RemoteState: "valid"},
	})
	if completion != 100 {
		t.Fatalf("completion %.0f with only a folder paused on the peer behind", completion)
	}
}

func TestFolderStatesUseTheWordsOfTheWebUI(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]string{
		"sync-preparing": "Preparing to Sync", "sync-waiting": "Waiting to Sync", "syncing": "Syncing",
		"scan-waiting": "Waiting to Scan", "scanning": "Scanning", "starting": "Starting",
		"clean-waiting": "Waiting to Clean", "cleaning": "Cleaning Versions", "error": "Stopped", "": "Unknown",
	} {
		if got := folderStatus(syncthing.Folder{}, syncthing.FolderStatus{State: state}).label; got != want {
			t.Errorf("%q shows as %q, want %q", state, got, want)
		}
	}
	unexpected := folderStatus(syncthing.Folder{Type: "receiveencrypted"},
		syncthing.FolderStatus{State: "idle", ReceiveOnlyTotalItems: 1})
	if unexpected.label != "Unexpected Items" {
		t.Errorf("unexpected items show as %q", unexpected.label)
	}
}
