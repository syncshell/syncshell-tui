// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

func (c *Client) hydrateBase(ctx context.Context, snapshot *Snapshot) error {
	var configRaw json.RawMessage
	var systemErrors struct {
		Errors []SystemError `json:"errors"`
	}
	var restartStatus RestartStatus
	var upgrade UpgradeInfo
	requests := []func() error{
		func() error { return c.get(ctx, "config", nil, &configRaw) },
		func() error { return c.get(ctx, "system/status", nil, &snapshot.System) },
		func() error { return c.get(ctx, "system/version", nil, &snapshot.Version) },
		func() error { return c.get(ctx, "system/connections", nil, &snapshot.Connections) },
		func() error { return c.get(ctx, "stats/folder", nil, &snapshot.FolderStats) },
		func() error { return c.get(ctx, "stats/device", nil, &snapshot.DeviceStats) },
		func() error { return c.get(ctx, "cluster/pending/devices", nil, &snapshot.PendingDevices) },
		func() error { return c.get(ctx, "cluster/pending/folders", nil, &snapshot.PendingFolders) },
		func() error { return c.get(ctx, "system/error", nil, &systemErrors) },
		func() error { return c.get(ctx, "config/restart-required", nil, &restartStatus) },
		func() error { return c.get(ctx, "system/upgrade", nil, &upgrade) },
		func() error { return c.get(ctx, "system/discovery", nil, &snapshot.Discovery) },
	}
	errorsByRequest := runRequests(requests, 8)
	if err := firstRequiredError(errorsByRequest[:4]); err != nil {
		return err
	}
	appendOptionalWarnings(snapshot, errorsByRequest[4:])
	if err := json.Unmarshal(configRaw, &snapshot.Config); err != nil {
		return failure(ErrorSchema, "hydrate",
			"Syncthing configuration response is invalid", err)
	}
	if strings.TrimSpace(snapshot.System.MyID) == "" {
		return failure(ErrorSchema, "hydrate", "Syncthing identity is missing", nil)
	}
	if expected := c.target.ExpectedDeviceID; expected != "" && snapshot.System.MyID != expected {
		return failure(ErrorIdentity, "hydrate",
			"Syncthing identity does not match the selected target", nil)
	}
	snapshot.Errors = systemErrors.Errors
	snapshot.RestartRequired = restartStatus.RequiresRestart
	if errorsByRequest[10] == nil {
		snapshot.Upgrade = &upgrade
	}
	sanitizeDiscovery(snapshot.Discovery)
	return nil
}

func appendOptionalWarnings(snapshot *Snapshot, requestErrors []error) {
	names := []string{
		"folder statistics", "device statistics", "pending devices",
		"pending folders", "system errors", "restart status", "upgrade status",
		"discovery cache",
	}
	for index, requestErr := range requestErrors {
		if requestErr != nil && names[index] != "upgrade status" {
			snapshot.Warnings = append(snapshot.Warnings,
				names[index]+": "+requestErr.Error())
		}
	}
}

func sanitizeDiscovery(discovery map[string]DiscoveryEntry) {
	for deviceID, entry := range discovery {
		for index, address := range entry.Addresses {
			if marker := strings.Index(address, "/?"); marker >= 0 {
				entry.Addresses[index] = address[:marker]
			}
		}
		discovery[deviceID] = entry
	}
}

func (c *Client) hydrateFolderStatus(ctx context.Context, snapshot *Snapshot) {
	snapshot.FolderStatus = make(map[string]FolderStatus, len(snapshot.Config.Folders))
	requests := make([]func() error, 0, len(snapshot.Config.Folders))
	var statusMu sync.Mutex
	var warningMu sync.Mutex
	for _, folder := range snapshot.Config.Folders {
		if folder.Paused {
			continue
		}
		folderID := folder.ID
		requests = append(requests, func() error {
			var status FolderStatus
			err := c.get(ctx, "db/status", url.Values{"folder": {folderID}}, &status)
			if err == nil {
				statusMu.Lock()
				snapshot.FolderStatus[folderID] = status
				statusMu.Unlock()
			} else {
				appendHydrationWarning(snapshot, &warningMu,
					"folder "+folderID+" status: "+err.Error())
			}
			return err
		})
	}
	_ = runRequests(requests, 8)
}

func (c *Client) hydrateCompletions(ctx context.Context, snapshot *Snapshot) {
	snapshot.Completion = make(map[string]map[string]Completion)
	var completionMu sync.Mutex
	var warningMu sync.Mutex
	var requests []func() error
	for _, folder := range snapshot.Config.Folders {
		for _, member := range folder.Devices {
			if member.DeviceID == snapshot.System.MyID {
				continue
			}
			folderID, deviceID := folder.ID, member.DeviceID
			requests = append(requests, func() error {
				completion, err := c.Completion(ctx, deviceID, folderID)
				if err == nil {
					completionMu.Lock()
					if snapshot.Completion[deviceID] == nil {
						snapshot.Completion[deviceID] = make(map[string]Completion)
					}
					snapshot.Completion[deviceID][folderID] = completion
					completionMu.Unlock()
				} else if !IsHTTPStatus(err, http.StatusNotFound) {
					appendHydrationWarning(snapshot, &warningMu,
						"device "+deviceID+" completion: "+err.Error())
				}
				return err
			})
		}
	}
	_ = runRequests(requests, 8)
}

func appendHydrationWarning(snapshot *Snapshot, mu *sync.Mutex, warning string) {
	mu.Lock()
	defer mu.Unlock()
	snapshot.Warnings = append(snapshot.Warnings, warning)
}
