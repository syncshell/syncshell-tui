// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// ConfigDocument reads the complete configuration without dropping unknown fields.
func (c *Client) ConfigDocument(ctx context.Context) (json.RawMessage, error) {
	var document json.RawMessage
	err := c.get(ctx, "config", nil, &document)
	return document, err
}

// ReplaceConfigDocument writes one complete configuration document.
func (c *Client) ReplaceConfigDocument(
	ctx context.Context,
	document json.RawMessage,
) error {
	return c.rawRequest(ctx, http.MethodPut, "config", nil, document, nil)
}

// Resource reads one complete folder or device configuration document.
func (c *Client) Resource(ctx context.Context, kind ResourceKind, id string) (json.RawMessage, error) {
	path, err := resourcePath(kind, id)
	if err != nil {
		return nil, err
	}
	var document json.RawMessage
	err = c.get(ctx, path, nil, &document)
	return document, err
}

// DefaultResource reads the daemon-provided default for a folder or device.
func (c *Client) DefaultResource(ctx context.Context, kind ResourceKind) (json.RawMessage, error) {
	if kind != ResourceFolder && kind != ResourceDevice {
		return nil, failure(ErrorConfig, "default", "resource kind is invalid", nil)
	}
	var document json.RawMessage
	err := c.get(ctx, "config/defaults/"+string(kind), nil, &document)
	return document, err
}

// AddResource adds one complete folder or device document.
func (c *Client) AddResource(ctx context.Context, kind ResourceKind, document json.RawMessage) error {
	path, err := resourceCollectionPath(kind)
	if err != nil {
		return err
	}
	return c.rawRequest(ctx, http.MethodPost, path, nil, document, nil)
}

// ReplaceResource replaces one complete folder or device document.
func (c *Client) ReplaceResource(
	ctx context.Context,
	kind ResourceKind,
	id string,
	document json.RawMessage,
) error {
	path, err := resourcePath(kind, id)
	if err != nil {
		return err
	}
	return c.rawRequest(ctx, http.MethodPut, path, nil, document, nil)
}

// DeleteResource removes one folder or remote device configuration.
func (c *Client) DeleteResource(ctx context.Context, kind ResourceKind, id string) error {
	path, err := resourcePath(kind, id)
	if err != nil {
		return err
	}
	return c.request(c.http, ctx, http.MethodDelete, path, nil, nil, true, nil)
}

// Section reads one independently writable configuration section.
func (c *Client) Section(ctx context.Context, section ConfigSection) (json.RawMessage, error) {
	if !validSection(section) {
		return nil, failure(ErrorConfig, "section", "configuration section is invalid", nil)
	}
	var document json.RawMessage
	err := c.get(ctx, "config/"+string(section), nil, &document)
	return document, err
}

// ReplaceSection writes all fields in one configuration section.
func (c *Client) ReplaceSection(
	ctx context.Context,
	section ConfigSection,
	document json.RawMessage,
) error {
	if !validSection(section) {
		return failure(ErrorConfig, "section", "configuration section is invalid", nil)
	}
	return c.rawRequest(ctx, http.MethodPut, "config/"+string(section), nil, document, nil)
}

// IgnorePatterns reads one folder's ignore file.
func (c *Client) IgnorePatterns(ctx context.Context, folderID string) (IgnorePatterns, error) {
	var patterns IgnorePatterns
	err := c.get(ctx, "db/ignores", url.Values{"folder": {folderID}}, &patterns)
	return patterns, err
}

// ReplaceIgnorePatterns writes one folder's ignore file.
func (c *Client) ReplaceIgnorePatterns(
	ctx context.Context,
	folderID string,
	patterns []string,
) error {
	return c.post(ctx, "db/ignores", url.Values{"folder": {folderID}},
		IgnorePatterns{Ignore: patterns}, nil)
}

// ValidateDeviceID normalizes and validates a device ID through the daemon.
func (c *Client) ValidateDeviceID(ctx context.Context, deviceID string) (string, error) {
	var result struct {
		ID string `json:"id"`
	}
	err := c.get(ctx, "svc/deviceid", url.Values{"id": {deviceID}}, &result)
	return result.ID, err
}

// RandomString requests a strong server-generated folder ID suggestion.
func (c *Client) RandomString(ctx context.Context, length int) (string, error) {
	var result struct {
		Random string `json:"random"`
	}
	err := c.get(ctx, "svc/random/string",
		url.Values{"length": {strconv.Itoa(length)}}, &result)
	return result.Random, err
}

// Themes reads browser GUI themes from the selected daemon's asset root.
func (c *Client) Themes(ctx context.Context) ([]string, error) {
	request, err := c.newRequestURL(ctx, http.MethodGet,
		c.base+"/themes.json", nil, true)
	if err != nil {
		return nil, err
	}
	var result ThemeList
	if err := c.doRequest(c.http, request, &result); err != nil {
		return nil, err
	}
	return result.Themes, nil
}

func resourceCollectionPath(kind ResourceKind) (string, error) {
	switch kind {
	case ResourceFolder:
		return "config/folders", nil
	case ResourceDevice:
		return "config/devices", nil
	default:
		return "", failure(ErrorConfig, "resource", "resource kind is invalid", nil)
	}
}

func resourcePath(kind ResourceKind, id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", failure(ErrorConfig, "resource", "resource identity is missing", nil)
	}
	collection, err := resourceCollectionPath(kind)
	if err != nil {
		return "", err
	}
	return collection + "/" + url.PathEscape(id), nil
}

func validSection(section ConfigSection) bool {
	switch section {
	case SectionOptions, SectionGUI, SectionLDAP, SectionDefaultFolder,
		SectionDefaultDevice, SectionDefaultIgnores:
		return true
	default:
		return false
	}
}

// SetResourcesPaused applies a bounded set of granular pause changes.
func (c *Client) SetResourcesPaused(
	ctx context.Context,
	kind ResourceKind,
	ids []string,
	paused bool,
) BulkFailures {
	failures := make(BulkFailures)
	requests := make([]func() error, 0, len(ids))
	var failureMu sync.Mutex
	for _, id := range ids {
		id := id
		requests = append(requests, func() error {
			var err error
			switch kind {
			case ResourceFolder:
				err = c.SetFolderPaused(ctx, id, paused)
			case ResourceDevice:
				err = c.SetDevicePaused(ctx, id, paused)
			default:
				err = failure(ErrorConfig, "pause", "resource kind is invalid", nil)
			}
			if err != nil {
				failureMu.Lock()
				failures[id] = err.Error()
				failureMu.Unlock()
			}
			return err
		})
	}
	_ = runRequests(requests, 4)
	return failures
}

// IgnoredEntries reads ignored devices and offered folders.
func (c *Client) IgnoredEntries(ctx context.Context) (IgnoredEntries, error) {
	var config struct {
		RemoteIgnoredDevices []IgnoredDevice `json:"remoteIgnoredDevices"`
		Devices              []struct {
			DeviceID       string          `json:"deviceID"`
			Name           string          `json:"name"`
			IgnoredFolders []IgnoredFolder `json:"ignoredFolders"`
		} `json:"devices"`
	}
	if err := c.get(ctx, "config", nil, &config); err != nil {
		return IgnoredEntries{}, err
	}
	result := IgnoredEntries{Devices: config.RemoteIgnoredDevices}
	for _, device := range config.Devices {
		for _, folder := range device.IgnoredFolders {
			folder.DeviceID = device.DeviceID
			folder.DeviceName = device.Name
			result.Folders = append(result.Folders, folder)
		}
	}
	return result, nil
}

// UnignoreDevice removes one peer from the persistent ignore set.
func (c *Client) UnignoreDevice(ctx context.Context, deviceID string) error {
	var config struct {
		RemoteIgnoredDevices []IgnoredDevice `json:"remoteIgnoredDevices"`
	}
	if err := c.get(ctx, "config", nil, &config); err != nil {
		return err
	}
	remaining := config.RemoteIgnoredDevices[:0]
	for _, device := range config.RemoteIgnoredDevices {
		if device.DeviceID != deviceID {
			remaining = append(remaining, device)
		}
	}
	return c.patch(ctx, "config", map[string]any{"remoteIgnoredDevices": remaining}, nil)
}

// UnignoreFolder removes one offered folder from a peer's ignore set.
func (c *Client) UnignoreFolder(ctx context.Context, deviceID, folderID string) error {
	document, err := c.Resource(ctx, ResourceDevice, deviceID)
	if err != nil {
		return err
	}
	var device map[string]any
	if err := json.Unmarshal(document, &device); err != nil {
		return failure(ErrorSchema, "unignore folder", "device response is invalid", err)
	}
	ignored, _ := device["ignoredFolders"].([]any)
	remaining := ignored[:0]
	for _, value := range ignored {
		entry, _ := value.(map[string]any)
		if entry["id"] != folderID {
			remaining = append(remaining, value)
		}
	}
	device["ignoredFolders"] = remaining
	updated, err := json.Marshal(device)
	if err != nil {
		return failure(ErrorSchema, "unignore folder", "could not encode device", err)
	}
	return c.ReplaceResource(ctx, ResourceDevice, deviceID, updated)
}
