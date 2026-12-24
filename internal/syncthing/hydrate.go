// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// hydrationConcurrency is 1: the reads take 1 to 13 ms each and share one
// connection anyway (see newTransport).
const hydrationConcurrency = 1

// hydrationRead is one independent request of a base hydration. A failed
// required read fails the hydration; an optional one only adds its warning,
// unless it has no warning label.
type hydrationRead struct {
	required bool
	warning  string
	read     func() error
}

// Hydrate reads the complete state needed for the overview and notices. The
// snapshot's cursor belongs to the event filter eventTypes.
func (c *Client) Hydrate(ctx context.Context, eventTypes []string) (Snapshot, error) {
	var snapshot Snapshot
	cursor, err := c.EventCursor(ctx, eventTypes)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot.Cursor = cursor
	if err := c.hydrateBase(ctx, &snapshot); err != nil {
		return Snapshot{}, err
	}
	c.hydrateFolderStatus(ctx, &snapshot)
	c.hydrateCompletions(ctx, &snapshot)
	slices.Sort(snapshot.Warnings)
	return snapshot, nil
}

func (c *Client) hydrateBase(ctx context.Context, snapshot *Snapshot) error {
	var configRaw json.RawMessage
	var systemErrors struct {
		Errors []SystemError `json:"errors"`
	}
	var restartStatus RestartStatus
	required := func(path string, destination any) hydrationRead {
		return hydrationRead{required: true, read: func() error {
			return c.get(ctx, path, nil, destination)
		}}
	}
	optional := func(warning, path string, destination any) hydrationRead {
		return hydrationRead{warning: warning, read: func() error {
			return c.get(ctx, path, nil, destination)
		}}
	}
	reads := []hydrationRead{
		required("config", &configRaw),
		required("system/status", &snapshot.System),
		required("system/version", &snapshot.Version),
		required("system/connections", &snapshot.Connections),
		optional("folder statistics", "stats/folder", &snapshot.FolderStats),
		optional("device statistics", "stats/device", &snapshot.DeviceStats),
		optional("pending devices", "cluster/pending/devices", &snapshot.PendingDevices),
		optional("pending folders", "cluster/pending/folders", &snapshot.PendingFolders),
		optional("system errors", "system/error", &systemErrors),
		optional("restart status", "config/restart-required", &restartStatus),
		optional("discovery cache", "system/discovery", &snapshot.Discovery),
	}
	readErrors := make([]error, len(reads))
	runBounded(len(reads), hydrationConcurrency, func(index int) {
		readErrors[index] = reads[index].read()
	})
	for index, read := range reads {
		if readErrors[index] == nil {
			continue
		}
		if read.required {
			return readErrors[index]
		}
		if read.warning != "" {
			snapshot.Warnings = append(snapshot.Warnings,
				read.warning+": "+readErrors[index].Error())
		}
	}
	if err := json.Unmarshal(configRaw, &snapshot.Config); err != nil {
		return failure("hydrate",
			"Syncthing configuration response is invalid", err)
	}
	if strings.TrimSpace(snapshot.System.MyID) == "" {
		return failure("hydrate", "Syncthing identity is missing", nil)
	}
	if expected := c.target.ExpectedDeviceID; expected != "" && snapshot.System.MyID != expected {
		return failure("hydrate",
			"Syncthing identity does not match the selected target", nil)
	}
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

func (c *Client) hydrateFolderStatus(ctx context.Context, snapshot *Snapshot) {
	folderIDs := make([]string, 0, len(snapshot.Config.Folders))
	for _, folder := range snapshot.Config.Folders {
		if !folder.Paused {
			folderIDs = append(folderIDs, folder.ID)
		}
	}
	statuses := make([]FolderStatus, len(folderIDs))
	readErrors := make([]error, len(folderIDs))
	runBounded(len(folderIDs), hydrationConcurrency, func(index int) {
		readErrors[index] = c.get(ctx, "db/status",
			url.Values{"folder": {folderIDs[index]}}, &statuses[index])
	})
	snapshot.FolderStatus = make(map[string]FolderStatus, len(folderIDs))
	for index, folderID := range folderIDs {
		if err := readErrors[index]; err != nil {
			snapshot.Warnings = append(snapshot.Warnings,
				"folder "+folderID+" status: "+err.Error())
			continue
		}
		snapshot.FolderStatus[folderID] = statuses[index]
	}
}

func (c *Client) hydrateCompletions(ctx context.Context, snapshot *Snapshot) {
	type membership struct{ folderID, deviceID string }
	var memberships []membership
	for _, folder := range snapshot.Config.Folders {
		for _, member := range folder.Devices {
			if member.DeviceID != snapshot.System.MyID {
				memberships = append(memberships, membership{folder.ID, member.DeviceID})
			}
		}
	}
	completions := make([]Completion, len(memberships))
	readErrors := make([]error, len(memberships))
	runBounded(len(memberships), hydrationConcurrency, func(index int) {
		completions[index], readErrors[index] = c.Completion(ctx,
			memberships[index].deviceID, memberships[index].folderID)
	})
	snapshot.Completion = make(map[string]map[string]Completion)
	for index, member := range memberships {
		if err := readErrors[index]; err != nil {
			if !IsHTTPStatus(err, http.StatusNotFound) {
				snapshot.Warnings = append(snapshot.Warnings,
					"device "+member.deviceID+" completion: "+err.Error())
			}
			continue
		}
		if snapshot.Completion[member.deviceID] == nil {
			snapshot.Completion[member.deviceID] = make(map[string]Completion)
		}
		snapshot.Completion[member.deviceID][member.folderID] = completions[index]
	}
}
