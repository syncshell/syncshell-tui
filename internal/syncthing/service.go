// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package syncthing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"
)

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
	return c.request(ctx, http.MethodDelete, path, query, nil, nil)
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
		return failure("options response is invalid", err)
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
	return c.patch(ctx, "config/options", patch)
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
			})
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
		err := c.patchField(ctx, ResourceDevice, deviceID, "ignoredFolders",
			func(ignored []any) ([]any, bool) {
				return append(withoutEntry(ignored, "id", folderID),
					map[string]any{"id": folderID, "label": label, "time": time.Now().UTC()}), true
			})
		if err != nil {
			return err
		}
		return c.DismissPending(ctx, deviceID, folderID)
	}
	if err := c.setIgnoredDevice(ctx, deviceID, map[string]any{
		"deviceID": deviceID,
		"name":     name,
		"address":  address,
		"time":     time.Now().UTC(),
	}); errors.Is(err, errVersioning) {
		return fmt.Errorf("%w; use Dismiss instead", err)
	} else if err != nil {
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
	return c.patchField(ctx, ResourceFolder, folderID, "devices",
		func(devices []any) ([]any, bool) {
			for _, value := range devices {
				entry, _ := value.(map[string]any)
				if entry["deviceID"] == deviceID {
					return nil, false
				}
			}
			return append(devices, map[string]any{"deviceID": deviceID, "encryptionPassword": "", "introducedBy": ""}), true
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

// Connections reads the state and the counters of all connections.
func (c *Client) Connections(ctx context.Context) (Connections, error) {
	var result Connections
	err := c.get(ctx, "system/connections", nil, &result)
	return result, err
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
		return failure("options response is invalid", err)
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
	})
}
