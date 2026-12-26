// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Hydrate reads the complete state needed for the overview and notices. The
// snapshot's cursor belongs to the event filter eventTypes.
func (c *Client) Hydrate(ctx context.Context, eventTypes []string) (Snapshot, error) {
	snapshot, err := c.HydrateBase(ctx, eventTypes)
	if err != nil {
		return Snapshot{}, err
	}
	if err := c.HydrateDetails(ctx, &snapshot); err != nil {
		return Snapshot{}, err
	}
	c.HydrateFolders(ctx, &snapshot)
	c.HydrateDevices(ctx, &snapshot)
	return snapshot, nil
}

// HydrateBase reads just enough to show every folder and device by name and to
// know that this is the expected Syncthing. The maps of all other parts stay
// nil until their own method has read them.
func (c *Client) HydrateBase(ctx context.Context, eventTypes []string) (Snapshot, error) {
	var snapshot Snapshot
	cursor, err := c.EventCursor(ctx, eventTypes)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot.Cursor = cursor
	if err := c.get(ctx, "config", nil, &snapshot.Config); err != nil {
		return Snapshot{}, err
	}
	if err := c.get(ctx, "system/status", nil, &snapshot.System); err != nil {
		return Snapshot{}, err
	}
	if strings.TrimSpace(snapshot.System.MyID) == "" {
		return Snapshot{}, failure("hydrate", "Syncthing identity is missing", nil)
	}
	if expected := c.target.ExpectedDeviceID; expected != "" && snapshot.System.MyID != expected {
		return Snapshot{}, failure("hydrate",
			"Syncthing identity does not match the selected target", nil)
	}
	return snapshot, nil
}

// HydrateDetails adds versions, connections, statistics, offers and errors.
func (c *Client) HydrateDetails(ctx context.Context, snapshot *Snapshot) error {
	var systemErrors struct {
		Errors []SystemError `json:"errors"`
	}
	var restartStatus RestartStatus
	// One after the other: the reads take 1 to 13 ms each and share one
	// connection anyway (see newTransport). A read with a warning is optional.
	for _, read := range []struct {
		path        string
		destination any
		warning     string
	}{
		{"system/version", &snapshot.Version, ""},
		{"system/connections", &snapshot.Connections, ""},
		{"stats/folder", &snapshot.FolderStats, "folder statistics"},
		{"stats/device", &snapshot.DeviceStats, "device statistics"},
		{"cluster/pending/devices", &snapshot.PendingDevices, "pending devices"},
		{"cluster/pending/folders", &snapshot.PendingFolders, "pending folders"},
		{"system/error", &systemErrors, "system errors"},
		{"config/restart-required", &restartStatus, "restart status"},
		{"system/discovery", &snapshot.Discovery, "discovery cache"},
	} {
		if err := c.get(ctx, read.path, nil, read.destination); err != nil {
			if read.warning == "" {
				return err
			}
			snapshot.Warnings = append(snapshot.Warnings, read.warning+": "+err.Error())
		}
	}
	if snapshot.Connections.Connections == nil {
		snapshot.Connections.Connections = map[string]Connection{} // read, but none
	}
	slices.Sort(snapshot.Warnings)
	snapshot.Errors = systemErrors.Errors
	snapshot.RestartRequired = restartStatus.RequiresRestart
	sanitizeDiscovery(snapshot.Discovery)
	return nil
}

func sanitizeDiscovery(discovery map[string]DiscoveryEntry) {
	for deviceID, entry := range discovery {
		for index, address := range entry.Addresses {
			if before, _, found := strings.Cut(address, "/?"); found {
				entry.Addresses[index] = before
			}
		}
		discovery[deviceID] = entry
	}
}

// HydrateFolders adds the state of every folder. An unreadable one is missing.
func (c *Client) HydrateFolders(ctx context.Context, snapshot *Snapshot) {
	// The caller may show the snapshot read so far: leave its warnings alone.
	snapshot.Warnings = slices.Clone(snapshot.Warnings)
	defer func() { slices.Sort(snapshot.Warnings) }()
	snapshot.FolderStatus = make(map[string]FolderStatus)
	for _, folder := range snapshot.Config.Folders {
		if folder.Paused {
			continue
		}
		var status FolderStatus
		if err := c.get(ctx, "db/status", url.Values{"folder": {folder.ID}}, &status); err != nil {
			snapshot.Warnings = append(snapshot.Warnings,
				"folder "+folder.ID+" status: "+err.Error())
			continue
		}
		snapshot.FolderStatus[folder.ID] = status
	}
}

// HydrateDevices adds how complete every device is, per folder.
func (c *Client) HydrateDevices(ctx context.Context, snapshot *Snapshot) {
	snapshot.Warnings = slices.Clone(snapshot.Warnings)
	defer func() { slices.Sort(snapshot.Warnings) }()
	snapshot.Completion = make(map[string]map[string]Completion)
	for _, folder := range snapshot.Config.Folders {
		for _, member := range folder.Devices {
			if member.DeviceID == snapshot.System.MyID {
				continue
			}
			completion, err := c.Completion(ctx, member.DeviceID, folder.ID)
			if err != nil {
				if !IsHTTPStatus(err, http.StatusNotFound) {
					snapshot.Warnings = append(snapshot.Warnings,
						"device "+member.DeviceID+" completion: "+err.Error())
				}
				continue
			}
			if snapshot.Completion[member.DeviceID] == nil {
				snapshot.Completion[member.DeviceID] = make(map[string]Completion)
			}
			snapshot.Completion[member.DeviceID][folder.ID] = completion
		}
	}
}
