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
	"slices"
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
	return c.request(ctx, c.http, http.MethodDelete, path, query, nil, nil)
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
	unwatched := slices.DeleteFunc(slices.Clone(folders), func(folder Folder) bool {
		return folder.FSWatcherEnabled
	})
	failures := applyBulk(unwatched, func(folder Folder) string { return folder.ID },
		func(folder Folder) error {
			interval := folder.RescanIntervalS
			if interval > 0 {
				interval = min(86400, interval*60)
			}
			return c.patch(ctx, "config/folders/"+url.PathEscape(folder.ID), map[string]any{
				"fsWatcherEnabled": true,
				"rescanIntervalS":  interval,
			}, nil)
		})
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
		err := c.updateResource(ctx, ResourceDevice, deviceID, "ignore folder",
			func(device map[string]any) bool {
				ignored, _ := device["ignoredFolders"].([]any)
				device["ignoredFolders"] = append(withoutEntry(ignored, "id", folderID),
					map[string]any{"id": folderID, "label": label, "time": time.Now().UTC()})
				return true
			})
		if err != nil {
			return err
		}
		return c.DismissPending(ctx, deviceID, folderID)
	}
	var config map[string]any
	if err := c.get(ctx, "config", nil, &config); err != nil {
		return err
	}
	ignored, _ := config["remoteIgnoredDevices"].([]any)
	entry := map[string]any{
		"deviceID": deviceID,
		"name":     name,
		"address":  address,
		"time":     time.Now().UTC(),
	}
	if err := c.patch(ctx, "config", map[string]any{
		"remoteIgnoredDevices": append(withoutEntry(ignored, "deviceID", deviceID), entry),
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
	return c.updateResource(ctx, ResourceFolder, folderID, "share folder",
		func(folder map[string]any) bool {
			devices, _ := folder["devices"].([]any)
			for _, value := range devices {
				entry, _ := value.(map[string]any)
				if entry["deviceID"] == deviceID {
					return false
				}
			}
			folder["devices"] = append(devices, map[string]any{"deviceID": deviceID})
			return true
		})
}

// Restart asks the daemon to restart.
func (c *Client) Restart(ctx context.Context) error {
	return c.post(ctx, "system/restart", nil, nil, nil)
}

// Shutdown asks the daemon to exit.
func (c *Client) Shutdown(ctx context.Context) error {
	return c.post(ctx, "system/shutdown", nil, nil, nil)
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
	temporary, err := os.CreateTemp(filepath.Dir(absolute), ".syncshell-support-*.tmp")
	if err != nil {
		return failure(ErrorConfig, "support bundle", "could not create output file", err)
	}
	defer os.Remove(temporary.Name())
	if err := c.downloadSupportBundle(ctx, temporary); err != nil {
		return err
	}
	// Link fails on an existing name, which rename would silently replace.
	if err := os.Link(temporary.Name(), absolute); err != nil {
		if errors.Is(err, os.ErrExist) {
			return failure(ErrorConfig, "support bundle", "output file already exists", err)
		}
		return failure(ErrorConfig, "support bundle", "could not finalize support bundle", err)
	}
	return nil
}

// downloadSupportBundle fills and always closes file.
func (c *Client) downloadSupportBundle(ctx context.Context, file *os.File) error {
	defer file.Close()
	if err := file.Chmod(0o600); err != nil {
		return failure(ErrorConfig, "support bundle", "could not protect output file", err)
	}
	request, err := c.newRequest(ctx, http.MethodGet, "debug/support", nil, nil)
	if err != nil {
		return err
	}
	response, err := c.longHTTP.Do(request)
	if err != nil {
		return classifyNetwork("support bundle", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return c.responseError("support bundle", response)
	}
	written, err := io.Copy(file, io.LimitReader(response.Body, maxSupportBundleBytes+1))
	if err == nil && written > maxSupportBundleBytes {
		err = errors.New("support bundle is too large")
	}
	if err == nil {
		err = file.Sync()
	}
	if err == nil {
		err = file.Close()
	}
	if err != nil {
		return failure(ErrorHTTP, "support bundle", "could not save support bundle", err)
	}
	return nil
}
