// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const bulkConcurrency = 4

// ConfigDocument reads the complete configuration without dropping unknown fields.
func (c *Client) ConfigDocument(ctx context.Context) (json.RawMessage, error) {
	var document json.RawMessage
	err := c.get(ctx, "config", nil, &document)
	return document, err
}

// PatchConfig replaces only the given top-level configuration keys.
//
// Syncthing has no PATCH for the whole configuration (only GET and PUT), so
// this reads it, replaces the given top-level keys and writes it back.
func (c *Client) PatchConfig(ctx context.Context, fields map[string]json.RawMessage) error {
	var config map[string]json.RawMessage
	if err := c.get(ctx, "config", nil, &config); err != nil {
		return err
	}
	if config == nil {
		return failure("config", "Syncthing configuration is invalid", nil)
	}
	for key, value := range fields {
		config[key] = value
	}
	document, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return c.rawRequest(ctx, http.MethodPut, "config", nil, document, nil)
}

// patchConfigValue replaces one top-level configuration key.
func (c *Client) patchConfigValue(ctx context.Context, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.PatchConfig(ctx, map[string]json.RawMessage{key: raw})
}

// PatchResource writes only the given fields of one folder or device.
func (c *Client) PatchResource(
	ctx context.Context,
	kind ResourceKind,
	id string,
	fields map[string]json.RawMessage,
) error {
	path, err := resourcePath(kind, id)
	if err != nil {
		return err
	}
	return c.patch(ctx, path, fields, nil)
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
		return nil, failure("default", "resource kind is invalid", nil)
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
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}

// Section reads one independently writable configuration section.
func (c *Client) Section(ctx context.Context, section ConfigSection) (json.RawMessage, error) {
	if !validSection(section) {
		return nil, failure("section", "configuration section is invalid", nil)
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
		return failure("section", "configuration section is invalid", nil)
	}
	return c.rawRequest(ctx, http.MethodPut, "config/"+string(section), nil, document, nil)
}

// PatchSection writes only the given fields of options or gui, so a field
// changed elsewhere meanwhile survives. Other sections lack partial writes.
func (c *Client) PatchSection(
	ctx context.Context,
	section ConfigSection,
	fields map[string]json.RawMessage,
) error {
	if section != SectionOptions && section != SectionGUI {
		return failure("section", "only options and gui take partial writes", nil)
	}
	return c.patch(ctx, "config/"+string(section), fields, nil)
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
	// Syncthing keeps a broken pattern and answers 200; only the body's error
	// says that the folder stopped because of it.
	var result struct {
		Error string `json:"error"`
	}
	if err := c.post(ctx, "db/ignores", url.Values{"folder": {folderID}},
		IgnorePatterns{Ignore: patterns}, &result); err != nil {
		return err
	}
	if result.Error != "" {
		return failure("ignore patterns", "Syncthing refused the ignore patterns: "+result.Error, nil)
	}
	return nil
}

// ValidateDeviceID normalizes and validates a device ID through the daemon.
func (c *Client) ValidateDeviceID(ctx context.Context, deviceID string) (string, error) {
	var result struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	if err := c.get(ctx, "svc/deviceid", url.Values{"id": {deviceID}}, &result); err != nil {
		return "", err
	}
	// Syncthing answers an invalid ID with an error field and no ID.
	if result.Error != "" || result.ID == "" {
		return "", failure("device id", "device ID is not valid: "+cmp.Or(result.Error, "no ID returned"), nil)
	}
	return result.ID, nil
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
	request, err := c.newRequestURL(ctx, http.MethodGet, c.base+"/themes.json", nil)
	if err != nil {
		return nil, err
	}
	var result ThemeList
	if err := c.doRequest(request, &result); err != nil {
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
		return "", failure("resource", "resource kind is invalid", nil)
	}
}

func resourcePath(kind ResourceKind, id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", failure("resource", "resource identity is missing", nil)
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
	return applyBulk(ids, func(id string) string { return id }, func(id string) error {
		switch kind {
		case ResourceFolder:
			return c.SetFolderPaused(ctx, id, paused)
		case ResourceDevice:
			return c.SetDevicePaused(ctx, id, paused)
		default:
			return failure("pause", "resource kind is invalid", nil)
		}
	})
}

// applyBulk runs independent mutations and keeps every failure by identity.
func applyBulk[T any](items []T, identity func(T) string, mutate func(T) error) BulkFailures {
	mutationErrors := make([]error, len(items))
	runBounded(len(items), bulkConcurrency, func(index int) {
		mutationErrors[index] = mutate(items[index])
	})
	failures := make(BulkFailures)
	for index, item := range items {
		if err := mutationErrors[index]; err != nil {
			failures[identity(item)] = err.Error()
		}
	}
	return failures
}

// patchField reads one folder or device, lets change derive one field from its
// current value, and patches only that field, so concurrent edits to other
// fields survive. change returns false when nothing needs writing.
func (c *Client) patchField(
	ctx context.Context,
	kind ResourceKind,
	id string,
	op string,
	field string,
	change func(current []any) ([]any, bool),
) error {
	current, err := c.Resource(ctx, kind, id)
	if err != nil {
		return err
	}
	var document map[string]any
	if err := json.Unmarshal(current, &document); err != nil {
		return failure(op, string(kind)+" response is invalid", err)
	}
	entries, _ := document[field].([]any)
	updated, ok := change(entries)
	if !ok {
		return nil
	}
	path, err := resourcePath(kind, id)
	if err != nil {
		return err
	}
	return c.patch(ctx, path, map[string]any{field: updated}, nil)
}

// withoutEntry removes the JSON objects whose key field equals value.
func withoutEntry(entries []any, key, value string) []any {
	return slices.DeleteFunc(entries, func(candidate any) bool {
		entry, _ := candidate.(map[string]any)
		return entry[key] == value
	})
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
	remaining := slices.DeleteFunc(config.RemoteIgnoredDevices, func(device IgnoredDevice) bool {
		return device.DeviceID == deviceID
	})
	return c.patchConfigValue(ctx, "remoteIgnoredDevices", remaining)
}

// UnignoreFolder removes one offered folder from a peer's ignore set.
func (c *Client) UnignoreFolder(ctx context.Context, deviceID, folderID string) error {
	return c.patchField(ctx, ResourceDevice, deviceID, "unignore folder", "ignoredFolders",
		func(ignored []any) ([]any, bool) {
			return withoutEntry(ignored, "id", folderID), true
		})
}
