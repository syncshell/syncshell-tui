// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxSupportBundleBytes = 256 << 20

// DismissPending removes one unaccepted device or folder offer.
func (c *Client) DismissPending(
	ctx context.Context,
	deviceID string,
	folderID string,
) error {
	path := "cluster/pending/devices"
	query := url.Values{"device": {deviceID}}
	if folderID != "" {
		path = "cluster/pending/folders"
		query.Set("folder", folderID)
	}
	return c.request(c.http, ctx, http.MethodDelete, path, query, nil, true, nil)
}

// ClearErrors acknowledges all current daemon errors.
func (c *Client) ClearErrors(ctx context.Context) error {
	return c.post(ctx, "system/error/clear", nil, nil, nil)
}

// AcknowledgeNotification removes one persisted notification from the pending set.
func (c *Client) AcknowledgeNotification(ctx context.Context, id string) error {
	return c.patchNotificationOptions(ctx, id, nil)
}

// SetNotificationOption changes one option and acknowledges its notice.
func (c *Client) SetNotificationOption(
	ctx context.Context,
	id string,
	key string,
	value bool,
) error {
	return c.patchNotificationOptions(ctx, id, map[string]any{key: value})
}

func (c *Client) patchNotificationOptions(
	ctx context.Context,
	id string,
	patch map[string]any,
) error {
	document, err := c.Section(ctx, SectionOptions)
	if err != nil {
		return err
	}
	var options map[string]any
	if err := json.Unmarshal(document, &options); err != nil {
		return failure(ErrorSchema, "notification", "options response is invalid", err)
	}
	values, _ := options["unackedNotificationIDs"].([]any)
	remaining := make([]string, 0, len(values))
	for _, candidate := range values {
		text, ok := candidate.(string)
		if ok && text != id {
			remaining = append(remaining, text)
		}
	}
	if patch == nil {
		patch = make(map[string]any)
	}
	patch["unackedNotificationIDs"] = remaining
	return c.patch(ctx, "config/options", patch, nil)
}

// EnableWatchers enables native watching and acknowledges the watcher notice.
func (c *Client) EnableWatchers(ctx context.Context, folders []Folder) BulkFailures {
	failures := make(BulkFailures)
	requests := make([]func() error, 0, len(folders))
	var failureMu sync.Mutex
	for _, folder := range folders {
		if folder.FSWatcherEnabled {
			continue
		}
		folder := folder
		requests = append(requests, func() error {
			interval := folder.RescanIntervalS
			if interval > 0 {
				interval = min(86400, interval*60)
			}
			err := c.patch(ctx, "config/folders/"+url.PathEscape(folder.ID), map[string]any{
				"fsWatcherEnabled": true,
				"rescanIntervalS":  interval,
			}, nil)
			if err != nil {
				failureMu.Lock()
				failures[folder.ID] = err.Error()
				failureMu.Unlock()
			}
			return err
		})
	}
	_ = runRequests(requests, 4)
	if len(failures) == 0 {
		if err := c.AcknowledgeNotification(ctx, "fsWatcherNotification"); err != nil {
			failures["notification"] = err.Error()
		}
	}
	return failures
}

// IgnorePending persists an ignored device or folder offer, then dismisses it.
func (c *Client) IgnorePending(
	ctx context.Context,
	deviceID string,
	folderID string,
	name string,
	address string,
	label string,
) error {
	if folderID != "" {
		document, err := c.Resource(ctx, ResourceDevice, deviceID)
		if err != nil {
			return err
		}
		var device map[string]any
		if err := json.Unmarshal(document, &device); err != nil {
			return failure(ErrorSchema, "ignore folder", "device response is invalid", err)
		}
		ignored, _ := device["ignoredFolders"].([]any)
		filtered := ignored[:0]
		for _, value := range ignored {
			entry, _ := value.(map[string]any)
			if entry["id"] != folderID {
				filtered = append(filtered, value)
			}
		}
		device["ignoredFolders"] = append(filtered, map[string]any{
			"id": folderID, "label": label, "time": time.Now().UTC(),
		})
		updated, err := json.Marshal(device)
		if err != nil {
			return failure(ErrorSchema, "ignore folder", "could not encode device", err)
		}
		if err := c.ReplaceResource(ctx, ResourceDevice, deviceID, updated); err != nil {
			return err
		}
		return c.DismissPending(ctx, deviceID, folderID)
	}
	var config map[string]any
	if err := c.get(ctx, "config", nil, &config); err != nil {
		return err
	}
	ignored, _ := config["remoteIgnoredDevices"].([]any)
	filtered := ignored[:0]
	for _, value := range ignored {
		entry, _ := value.(map[string]any)
		if entry["deviceID"] != deviceID {
			filtered = append(filtered, value)
		}
	}
	entry := map[string]any{
		"deviceID": deviceID,
		"name":     name,
		"address":  address,
		"time":     time.Now().UTC(),
	}
	if err := c.patch(ctx, "config", map[string]any{
		"remoteIgnoredDevices": append(filtered, entry),
	}, nil); err != nil {
		return err
	}
	return c.DismissPending(ctx, deviceID, "")
}

// ShareFolder adds one device membership while preserving existing members.
func (c *Client) ShareFolder(
	ctx context.Context,
	folderID string,
	deviceID string,
) error {
	document, err := c.Resource(ctx, ResourceFolder, folderID)
	if err != nil {
		return err
	}
	var folder map[string]any
	if err := json.Unmarshal(document, &folder); err != nil {
		return failure(ErrorSchema, "share folder", "folder response is invalid", err)
	}
	devices, _ := folder["devices"].([]any)
	for _, value := range devices {
		entry, _ := value.(map[string]any)
		if entry["deviceID"] == deviceID {
			return nil
		}
	}
	folder["devices"] = append(devices, map[string]any{"deviceID": deviceID})
	updated, err := json.Marshal(folder)
	if err != nil {
		return failure(ErrorSchema, "share folder", "could not encode folder", err)
	}
	return c.ReplaceResource(ctx, ResourceFolder, folderID, updated)
}

// SystemAction requests restart, shutdown, or self-upgrade.
func (c *Client) SystemAction(ctx context.Context, action string) error {
	switch action {
	case "restart", "shutdown":
		return c.post(ctx, "system/"+action, nil, nil, nil)
	case "upgrade":
		return c.request(c.longHTTP, ctx, http.MethodPost,
			"system/upgrade", nil, nil, true, nil)
	default:
		return failure(ErrorConfig, "system action", "system action is invalid", nil)
	}
}

// Logs reads daemon log entries since the supplied timestamp.
func (c *Client) Logs(ctx context.Context, since time.Time) (LogResponse, error) {
	query := url.Values{}
	if !since.IsZero() {
		query.Set("since", since.Format(time.RFC3339Nano))
	}
	var result LogResponse
	err := c.get(ctx, "system/log", query, &result)
	return result, err
}

// LogFacilities reads current daemon log levels.
func (c *Client) LogFacilities(ctx context.Context) (LogFacilities, error) {
	var result LogFacilities
	err := c.get(ctx, "system/loglevels", nil, &result)
	return result, err
}

// ReplaceLogLevels writes the complete current facility-level mapping.
func (c *Client) ReplaceLogLevels(ctx context.Context, levels map[string]string) error {
	return c.post(ctx, "system/loglevels", nil, levels, nil)
}

// UsageReport reads one report schema version for local preview.
func (c *Client) UsageReport(ctx context.Context, version int) (json.RawMessage, error) {
	var report json.RawMessage
	err := c.get(ctx, "svc/report", url.Values{"version": {fmt.Sprint(version)}}, &report)
	return report, err
}

// SetUsageReporting records the user's decision for the current report schema.
func (c *Client) SetUsageReporting(ctx context.Context, version int, accepted bool) error {
	document, err := c.Section(ctx, SectionOptions)
	if err != nil {
		return err
	}
	var options struct {
		URAccepted int `json:"urAccepted"`
	}
	if err := json.Unmarshal(document, &options); err != nil {
		return failure(ErrorSchema, "usage reporting", "options response is invalid", err)
	}
	acceptedVersion := options.URAccepted
	if accepted {
		acceptedVersion = version
	} else if acceptedVersion == 0 {
		acceptedVersion = -1
	}
	return c.patch(ctx, "config/options", map[string]int{
		"urAccepted": acceptedVersion,
		"urSeen":     version,
	}, nil)
}

// SaveSupportBundle saves a private bundle without replacing an existing file.
func (c *Client) SaveSupportBundle(ctx context.Context, path string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return failure(ErrorConfig, "support bundle", "output path is invalid", err)
	}
	directory := filepath.Dir(absolute)
	temporary, err := os.CreateTemp(directory, ".syncshell-support-*.tmp")
	if err != nil {
		return failure(ErrorConfig, "support bundle", "could not create output file", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return failure(ErrorConfig, "support bundle", "could not protect output file", err)
	}
	request, err := c.newRequest(ctx, http.MethodGet, "debug/support", nil, nil, true)
	if err != nil {
		temporary.Close()
		return err
	}
	response, err := c.longHTTP.Do(request)
	if err != nil {
		temporary.Close()
		return classifyNetwork("support bundle", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		temporary.Close()
		return c.responseError("support bundle", response)
	}
	written, copyErr := io.Copy(temporary,
		io.LimitReader(response.Body, maxSupportBundleBytes+1))
	if copyErr == nil && written > maxSupportBundleBytes {
		copyErr = errors.New("support bundle is too large")
	}
	if copyErr == nil {
		copyErr = temporary.Sync()
	}
	if closeErr := temporary.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		return failure(ErrorHTTP, "support bundle", "could not save support bundle", copyErr)
	}
	if err := os.Link(temporaryPath, absolute); err != nil {
		if errors.Is(err, os.ErrExist) {
			return failure(ErrorConfig, "support bundle", "output file already exists", err)
		}
		return failure(ErrorConfig, "support bundle", "could not finalize support bundle", err)
	}
	return nil
}
