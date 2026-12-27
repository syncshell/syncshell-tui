// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package syncthing

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
func (c *Client) PatchConfig(ctx context.Context, fields map[string]json.RawMessage) error {
	return c.changeConfig(ctx, func(config map[string]json.RawMessage) error {
		maps.Copy(config, fields)
		return nil
	})
}

// changeConfig reads the whole configuration, changes it and writes it back:
// Syncthing has only GET and PUT for it, no PATCH. It refuses where the PUT
// would change the versioning of a folder as well, see takesDefaults.
func (c *Client) changeConfig(ctx context.Context, change func(map[string]json.RawMessage) error) error {
	var config map[string]json.RawMessage
	if err := c.get(ctx, "config", nil, &config); err != nil {
		return err
	}
	if config == nil {
		return failure("Syncthing configuration is invalid", nil)
	}
	if err := keepsVersioning(config); err != nil {
		return err
	}
	if err := change(config); err != nil {
		return err
	}
	document, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return c.rawRequest(ctx, http.MethodPut, "config", document)
}

// setIgnoredDevice drops a device from the ignored ones and adds entry, if any.
func (c *Client) setIgnoredDevice(ctx context.Context, deviceID string, entry ...any) error {
	return c.changeConfig(ctx, func(config map[string]json.RawMessage) error {
		var ignored []any
		if raw := config["remoteIgnoredDevices"]; raw != nil {
			if err := json.Unmarshal(raw, &ignored); err != nil {
				return err
			}
		}
		var err error
		config["remoteIgnoredDevices"], err = json.Marshal(
			append(withoutEntry(ignored, "deviceID", deviceID), entry...))
		return err
	})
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
	if members := fields["devices"]; kind == ResourceFolder && members != nil {
		fields = maps.Clone(fields)
		if fields["devices"], err = completeMembers(members); err != nil {
			return err
		}
	}
	return c.patch(ctx, path, fields)
}

// completeMembers gives every member of a folder all of its fields. Syncthing
// reads a changed list over the old one, so a device in the place of a removed
// one would take over the encryption password that it does not name itself.
func completeMembers(members json.RawMessage) (json.RawMessage, error) {
	var list []map[string]any
	if err := json.Unmarshal(members, &list); err != nil {
		return nil, failure("folder sharing is invalid", err)
	}
	for _, member := range list {
		for _, field := range []string{"encryptionPassword", "introducedBy"} {
			if _, ok := member[field]; !ok {
				member[field] = ""
			}
		}
	}
	return json.Marshal(list)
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
		return nil, failure("resource kind is invalid", nil)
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
	return c.rawRequest(ctx, http.MethodPost, path, document)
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
		return nil, failure("configuration section is invalid", nil)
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
		return failure("configuration section is invalid", nil)
	}
	return c.rawRequest(ctx, http.MethodPut, "config/"+string(section), document)
}

// PatchSection writes only the given fields of options or gui, so a field
// changed elsewhere meanwhile survives. Other sections lack partial writes.
func (c *Client) PatchSection(
	ctx context.Context,
	section ConfigSection,
	fields map[string]json.RawMessage,
) error {
	if section != SectionOptions && section != SectionGUI {
		return failure("only options and gui take partial writes", nil)
	}
	return c.patch(ctx, "config/"+string(section), fields)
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
		return "", failure("resource kind is invalid", nil)
	}
}

func resourcePath(kind ResourceKind, id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", failure("resource identity is missing", nil)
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

// SetResourcesPaused pauses or resumes several folders or devices in one
// request, so it happens for all or for none and Syncthing saves only once.
// They are read right before, and only those that change are sent: whatever is
// changed elsewhere in the rest of the configuration survives.
//
// Folders that takesDefaults names are the exception, with a PATCH for each.
func (c *Client) SetResourcesPaused(
	ctx context.Context,
	kind ResourceKind,
	ids []string,
	paused bool,
) error {
	path, err := resourceCollectionPath(kind)
	if err != nil {
		return err
	}
	var current []map[string]json.RawMessage
	if err := c.get(ctx, path, nil, &current); err != nil {
		return err
	}
	var defaults map[string]json.RawMessage
	if kind == ResourceFolder {
		if err := c.get(ctx, "config/defaults/folder", nil, &defaults); err != nil {
			return err
		}
	}
	key := map[ResourceKind]string{ResourceFolder: "id", ResourceDevice: "deviceID"}[kind]
	value := json.RawMessage(strconv.FormatBool(paused))
	var together []map[string]json.RawMessage
	var alone []string
	for _, item := range current {
		var id string
		if err := json.Unmarshal(item[key], &id); err != nil {
			return failure("Syncthing sent an entry without an identity", err)
		}
		if !slices.Contains(ids, id) || string(item["paused"]) == string(value) {
			continue
		}
		if takesDefaults(item, defaults) {
			alone = append(alone, id)
			continue
		}
		item["paused"] = value
		together = append(together, item)
	}
	if len(together) > 0 {
		if err := c.jsonRequest(ctx, http.MethodPut, path, nil, together, nil); err != nil {
			return err
		}
	}
	failures := applyBulk(alone, func(id string) string { return id }, func(id string) error {
		return c.SetFolderPaused(ctx, id, paused)
	})
	if len(failures) > 0 {
		id := slices.Min(slices.Collect(maps.Keys(failures)))
		return failure(fmt.Sprintf("%d of %d folders were not changed; %s: %s",
			len(failures), len(together)+len(alone), id, failures[id]), nil)
	}
	return nil
}

var errVersioning = errors.New("nothing was changed: it would also change the file versioning")

// keepsVersioning names the first folder with versioning that takesDefaults.
func keepsVersioning(config map[string]json.RawMessage) error {
	var folders []map[string]json.RawMessage
	var defaults struct {
		Folder map[string]json.RawMessage `json:"folder"`
	}
	if config["folders"] == nil || config["defaults"] == nil {
		return nil
	}
	if err := errors.Join(json.Unmarshal(config["folders"], &folders),
		json.Unmarshal(config["defaults"], &defaults)); err != nil {
		return failure("Syncthing configuration is invalid", err)
	}
	for _, folder := range folders {
		var versioning struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(folder["versioning"], &versioning)
		if versioning.Type == "" || defaults.Folder == nil || !takesDefaults(folder, defaults.Folder) {
			continue
		}
		var id, label string
		_ = json.Unmarshal(folder["id"], &id)
		_ = json.Unmarshal(folder["label"], &label)
		return fmt.Errorf("%w of %s", errVersioning, cmp.Or(label, id))
	}
	return nil
}

// takesDefaults reports whether a PUT of the folder would change its
// versioning: Syncthing adds the parameters of the folder defaults that the
// folder does not have. One of them, cleanoutDays, deletes old versions.
func takesDefaults(folder, defaults map[string]json.RawMessage) bool {
	var own, added struct {
		Params map[string]json.RawMessage `json:"params"`
	}
	if defaults["versioning"] == nil || json.Unmarshal(defaults["versioning"], &added) != nil {
		return defaults != nil // not known, so better alone
	}
	if json.Unmarshal(folder["versioning"], &own) != nil {
		return true
	}
	for name := range added.Params {
		if _, ok := own.Params[name]; !ok {
			return true
		}
	}
	return false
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
	field string,
	change func(current []any) ([]any, bool),
) error {
	current, err := c.Resource(ctx, kind, id)
	if err != nil {
		return err
	}
	var document map[string]any
	if err := json.Unmarshal(current, &document); err != nil {
		return failure(string(kind)+" response is invalid", err)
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
	return c.patch(ctx, path, map[string]any{field: updated})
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
	return c.setIgnoredDevice(ctx, deviceID)
}

// UnignoreFolder removes one offered folder from a peer's ignore set.
func (c *Client) UnignoreFolder(ctx context.Context, deviceID, folderID string) error {
	return c.patchField(ctx, ResourceDevice, deviceID, "ignoredFolders",
		func(ignored []any) ([]any, bool) {
			return withoutEntry(ignored, "id", folderID), true
		})
}
